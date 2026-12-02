#!/usr/bin/env python3
"""mkdex.py — build the classes.dex fixture the DexVM smoke test runs.

This emits a real DEX (header, ids, class_data, code_items and encoded static
values), not a mock: test.HelloActivity extends android.app.Activity and its
onCreate does what the interpreter must agree with Dalvik about — a counted
loop, an int-array sum, object creation plus a virtual override, a null throw
caught by an all-catch handler, and finish(). The C test reads the resulting
static fields through the Java environment afterwards.

Usage: mkdex.py OUT.apk
"""
import hashlib
import struct
import sys
import zipfile
import zlib

ACT = "Landroid/app/Activity;"
OBJ = "Ljava/lang/Object;"
BUNDLE = "Landroid/os/Bundle;"
STR = "Ljava/lang/String;"
SYS = "Ljava/lang/System;"
PM = "Landroid/content/pm/PackageManager;"
HELLO = "Ltest/HelloActivity;"
HELPER = "Ltest/Helper;"
HELPER2 = "Ltest/Helper2;"
SETCHECK = "Ltest/SetCheck;"
BOOM = "Ltest/Boom;"
BOOMERR = "Ltest/BoomError;"
RTE = "Ljava/lang/RuntimeException;"
CTORTHROW = "Ltest/CtorThrowActivity;"
ONTHROW = "Ltest/OnCreateThrowActivity;"


def u16(n):
    return struct.pack("<H", n & 0xFFFF)


def u32(n):
    return struct.pack("<I", n & 0xFFFFFFFF)


def uleb(n):
    out = bytearray()
    while True:
        b = n & 0x7F
        n >>= 7
        if n:
            out.append(b | 0x80)
        else:
            out.append(b)
            return bytes(out)


def sleb(n):
    out = bytearray()
    more = True
    while more:
        b = n & 0x7F
        n >>= 7
        if (n == 0 and not (b & 0x40)) or (n == -1 and (b & 0x40)):
            more = False
        else:
            b |= 0x80
        out.append(b)
    return bytes(out)


def enc_int(v):
    """encoded_value for an int; only the small values this fixture uses."""
    assert 0 <= v <= 0xFF
    return bytes([0x04, v])


def enc_string(idx):
    if idx <= 0xFF:
        return bytes([0x17]) + uleb(idx)
    if idx <= 0xFFFF:
        return bytes([0x37]) + u16(idx)
    return bytes([0x57]) + bytes([idx & 0xFF, (idx >> 8) & 0xFF, (idx >> 16) & 0xFF, (idx >> 24) & 0xFF])


def sig_params(sig):
    """Descriptors of one method signature, objects and arrays included."""
    assert sig[0] == "("
    out = []
    i = 1
    while sig[i] != ")":
        start = i
        while sig[i] == "[":
            i += 1
        if sig[i] == "L":
            i = sig.index(";", i) + 1
        else:
            i += 1
        out.append(sig[start:i])
    return out


def sig_ret(sig):
    return sig[sig.index(")") + 1:]


def shorty(sig):
    chars = []

    def one(d):
        return d[0] if d[0] in "VZBSCIJFD" else "L"

    chars.append(one(sig_ret(sig)))
    for p in sig_params(sig):
        chars.append(one(p))
    return "".join(chars)


class Asm:
    """One method body. Ops are symbolic; ids are resolved at assembly."""

    KINDS = {"virtual": 0x6E, "super": 0x6F, "direct": 0x70, "static": 0x71, "interface": 0x72}

    def __init__(self, regs, ins, outs):
        self.regs = regs
        self.ins = ins
        self.outs = outs
        self.ops = []
        self.labels = {}
        self.tries = []
        self.typed = []  # (type descriptor, handler label) before the catch-all
        self.payloads = []  # switch payloads, placed after the method's code
        self.switch_addrs = {}

    def label(self, name):
        self.ops.append(("label", name))

    def const4(self, r, lit):
        self.ops.append(("const4", r, lit))

    def const16(self, r, lit):
        self.ops.append(("const16", r, lit))

    def sget(self, r, field):
        self.ops.append(("sget", r, field))

    def sget_object(self, r, field):
        self.ops.append(("sget_object", r, field))

    def sput(self, r, field):
        self.ops.append(("sput", r, field))

    def iget(self, dest, obj, field):
        self.ops.append(("iget", dest, obj, field))

    def iput(self, val, obj, field):
        self.ops.append(("iput", val, obj, field))

    def newinst(self, desc, r):
        self.ops.append(("newinst", desc, r))

    def newarray(self, desc, dest, size):
        self.ops.append(("newarray", desc, dest, size))

    def check_cast(self, r, desc):
        self.ops.append(("check_cast", r, desc))

    def packed_switch(self, r, cases):
        """cases is [(key, label), ...] for consecutive keys."""
        self.payloads.append(("packed", cases))
        self.ops.append(("packed_switch", r, len(self.payloads) - 1))

    def arraylength(self, dest, arr):
        self.ops.append(("arraylength", dest, arr))

    def filled_range(self, desc, dest, first, count):
        self.ops.append(("filled_range", desc, dest, first, count))

    def aget_wide(self, dest, arr, idx):
        self.ops.append(("aget_wide", dest, arr, idx))

    def sput_wide(self, r, field):
        self.ops.append(("sput_wide", r, field))

    def aget(self, dest, arr, idx):
        self.ops.append(("aget", dest, arr, idx))

    def aput(self, val, arr, idx):
        self.ops.append(("aput", val, arr, idx))

    def add2(self, a, b):
        self.ops.append(("add2", a, b))

    def mul2(self, a, b):
        self.ops.append(("mul2", a, b))

    def add_int(self, dest, a, b):
        self.ops.append(("addint", dest, a, b))

    def add8(self, a, b, lit):
        self.ops.append(("add8", a, b, lit))

    def const_wide16(self, r, lit):
        self.ops.append(("const_wide16", r, lit))

    def int_to_byte(self, dest, src):
        self.ops.append(("int_to_byte", dest, src))

    def div_int(self, dest, a, b):
        self.ops.append(("div_int", dest, a, b))

    def div2(self, a, b):
        self.ops.append(("div2", a, b))

    def add_long2(self, a, b):
        self.ops.append(("add_long2", a, b))

    def move_result_wide(self, r):
        self.ops.append(("move_result_wide", r))

    def move_result_object(self, r):
        self.ops.append(("move_result_object", r))

    def return_wide(self, r):
        self.ops.append(("return_wide", r))

    def invoke(self, kind, method, regs):
        assert 1 <= len(regs) <= 5
        self.ops.append(("invoke", kind, method, tuple(regs)))

    def invoke_bad_count(self, kind, method, regs, count):
        """A malformed 35c invoke: the A nibble is a word count above 5."""
        self.ops.append(("invoke", kind, method, tuple(regs), count))

    def unsupported(self, opcode):
        self.ops.append(("unsupported", opcode))

    def move_result(self, r):
        self.ops.append(("move_result", r))

    def throw(self, r):
        self.ops.append(("throw", r))

    def return_void(self):
        self.ops.append(("return_void",))

    def return_(self, r):
        self.ops.append(("return", r))

    def if_(self, op, a, b, label):
        self.ops.append(("if", op, a, b, label))

    def goto(self, label):
        self.ops.append(("goto", label))

    def _layout(self):
        addr = 0
        sizes = {
            "label": 0, "const4": 1, "const16": 2, "sget": 2, "sget_object": 2, "sput": 2,
            "iget": 2, "iput": 2, "newinst": 2, "newarray": 2,
            "arraylength": 1, "aget": 2, "aput": 2, "add2": 1, "mul2": 1,
            "addint": 2, "add8": 2, "invoke": 3, "move_result": 1, "throw": 1,
            "return_void": 1, "return": 1, "if": 2, "goto": 1,
            "const_wide16": 2, "int_to_byte": 1, "div_int": 2, "div2": 1, "add_long2": 1,
            "move_result_wide": 1, "return_wide": 1, "filled_range": 3, "aget_wide": 2,
            "sput_wide": 2, "move_result_object": 1, "unsupported": 1,
            "check_cast": 2, "packed_switch": 3,
        }
        for op in self.ops:
            if op[0] == "label":
                self.labels[op[1]] = addr
            elif op[0] == "packed_switch":
                self.switch_addrs[op[2]] = addr
                addr += sizes[op[0]]
            else:
                addr += sizes[op[0]]
        # Payloads follow the code and start on a 4-byte boundary. Their unit
        # count is 4 + 2*n (packed), not the doubled count an earlier reader
        # assumed.
        for kind, cases in self.payloads:
            assert kind == "packed"
            if addr & 1:
                addr += 1
            addr += 4 + 2 * len(cases)
        return addr

    def assemble(self, dex):
        size = self._layout()
        units = []
        for op in self.ops:
            name = op[0]
            addr = len(units)
            if name == "label":
                continue
            if name == "const4":
                units.append(0x12 | (op[1] << 8) | ((op[2] & 0xF) << 12))
            elif name == "const16":
                units += [0x13 | (op[1] << 8), op[2] & 0xFFFF]
            elif name == "sget":
                units += [0x60 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "sget_object":
                units += [0x62 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "sput":
                units += [0x67 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "iget":
                units += [0x52 | (op[1] << 8) | (op[2] << 12), dex.fidx[op[3]]]
            elif name == "iput":
                units += [0x59 | (op[1] << 8) | (op[2] << 12), dex.fidx[op[3]]]
            elif name == "newinst":
                units += [0x22 | (op[2] << 8), dex.tidx[op[1]]]
            elif name == "newarray":
                units += [0x23 | (op[2] << 8) | (op[3] << 12), dex.tidx[op[1]]]
            elif name == "check_cast":
                units += [0x1F | (op[1] << 8), dex.tidx[op[2]]]
            elif name == "packed_switch":
                # The payload address is known after the code is laid out; its
                # offset is filled below once the payloads are placed.
                units += [0x2B | (op[1] << 8), 0, 0]
            elif name == "arraylength":
                units.append(0x21 | (op[1] << 8) | (op[2] << 12))
            elif name == "filled_range":
                units += [0x25 | (op[4] << 8), op[3], dex.tidx[op[1]]]
            elif name == "aget_wide":
                units += [0x45 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "sput_wide":
                units += [0x69 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "move_result_object":
                units.append(0x0C | (op[1] << 8))
            elif name == "aget":
                units += [0x44 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "aput":
                units += [0x4D | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "add2":
                units.append(0xB0 | (op[1] << 8) | (op[2] << 12))
            elif name == "mul2":
                units.append(0xB2 | (op[1] << 8) | (op[2] << 12))
            elif name == "addint":
                units += [0x90 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "add8":
                units += [0xD8 | (op[1] << 8) | (op[2] << 12), op[3] & 0xFF]
            elif name == "const_wide16":
                units += [0x16 | (op[1] << 8), op[2] & 0xFFFF]
            elif name == "int_to_byte":
                units.append(0x84 | (op[1] << 8) | (op[2] << 12))
            elif name == "div_int":
                units += [0x93 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "div2":
                units.append(0xB3 | (op[1] << 8) | (op[2] << 12))
            elif name == "add_long2":
                units.append(0xBB | (op[1] << 8) | (op[2] << 12))
            elif name == "move_result_wide":
                units.append(0x0B | (op[1] << 8))
            elif name == "return_wide":
                units.append(0x10 | (op[1] << 8))
            elif name == "invoke":
                kind, method, regs = op[1], op[2], op[3]
                count = op[4] if len(op) > 4 else len(regs)
                g = regs[4] if len(regs) == 5 else 0
                padded = tuple(regs) + (0,) * (4 - len(regs))
                units += [
                    self.KINDS[kind] | (g << 8) | (count << 12),
                    dex.midx[method],
                    padded[0] | (padded[1] << 4) | (padded[2] << 8) | (padded[3] << 12),
                ]
            elif name == "unsupported":
                units.append(op[1])
            elif name == "move_result":
                units.append(0x0A | (op[1] << 8))
            elif name == "throw":
                units.append(0x27 | (op[1] << 8))
            elif name == "return_void":
                units.append(0x0E)
            elif name == "return":
                units.append(0x0F | (op[1] << 8))
            elif name == "if":
                ifops = {"if-eq": 0x32, "if-ne": 0x33, "if-lt": 0x34, "if-ge": 0x35,
                         "if-gt": 0x36, "if-le": 0x37}
                target = self.labels[op[4]] - addr
                assert -0x8000 <= target <= 0x7FFF, "if offset out of range"
                units += [ifops[op[1]] | (op[2] << 8) | (op[3] << 12), target & 0xFFFF]
            elif name == "goto":
                target = self.labels[op[1]] - addr
                assert -128 <= target <= 127, "goto offset out of range"
                units.append(0x28 | ((target & 0xFF) << 8))
            else:
                raise AssertionError(name)
        for i, (kind, cases) in enumerate(self.payloads):
            if len(units) & 1:
                units.append(0)
            payload_addr = len(units)
            switch_addr = self.switch_addrs[i]
            # Backpatch the 31t offset in the switch instruction.
            off = (payload_addr - switch_addr) & 0xFFFFFFFF
            # Locate this switch by its recorded address; labels are unit
            # addresses, so the instruction sits exactly there.
            units[switch_addr + 1] = off & 0xFFFF
            units[switch_addr + 2] = (off >> 16) & 0xFFFF
            first = cases[0][0]
            units += [0x0100, len(cases), first & 0xFFFF, (first >> 16) & 0xFFFF]
            for key, label in cases:
                delta = (self.labels[label] - switch_addr) & 0xFFFFFFFF
                units += [delta & 0xFFFF, (delta >> 16) & 0xFFFF]
        assert len(units) == size, (len(units), size)
        return units


class Dex:
    def __init__(self):
        self.strings = set()
        self.types = set()
        self.protos = set()
        self.fields = set()
        self.methods = set()
        self.classes = []

    def s(self, text):
        self.strings.add(text)
        return text

    def t(self, desc):
        self.types.add(desc)
        self.s(desc)
        return desc

    def proto(self, sig):
        ret = self.t(sig_ret(sig))
        params = tuple(self.t(p) for p in sig_params(sig))
        self.s(shorty(sig))
        self.protos.add((ret, params))
        return (ret, params)

    def field(self, key):
        owner, name, ty = key
        self.t(owner), self.t(ty), self.s(name)
        self.fields.add(key)

    def method(self, key):
        owner, name, sig = key
        self.t(owner), self.s(name), self.proto(sig)
        self.methods.add(key)

    def add_class(self, name, super_name, access, static_fields, instance_fields, methods):
        self.t(name)
        if super_name:
            self.t(super_name)
        for name2, ty, value in static_fields:
            self.t(ty)
            self.field((name, name2, ty))
            if isinstance(value, str):
                self.s(value)
        for name2, ty in instance_fields:
            self.t(ty)
            self.field((name, name2, ty))
        for name2, sig, access2, asm in methods:
            self.method((name, name2, sig))
            self.s(name2)
            self.proto(sig)
            # Everything the body names (framework calls, its own fields, the
            # classes it allocates) has to be in the id tables too.
            for op in asm.ops if asm else []:
                if op[0] == "invoke":
                    self.method(op[2])
                elif op[0] in ("sget", "sput"):
                    self.field(op[2])
                elif op[0] in ("iget", "iput"):
                    self.field(op[3])
                elif op[0] in ("newinst", "newarray", "filled_range"):
                    self.t(op[1])
                elif op[0] == "sput_wide":
                    self.field(op[2])
            for desc, _ in (asm.typed if asm else []):
                self.t(desc)
        self.classes.append({
            "name": name, "super": super_name, "access": access,
            "static_fields": static_fields, "instance_fields": instance_fields,
            "methods": methods,
        })

    def finish(self):
        # string_ids must be sorted by UTF-16 code units; ASCII throughout.
        self.string_list = sorted(self.strings)
        self.sidx = {s: i for i, s in enumerate(self.string_list)}
        # type_ids sorted by their descriptor's string index.
        self.type_list = sorted(self.types, key=lambda d: self.sidx[d])
        self.tidx = {d: i for i, d in enumerate(self.type_list)}
        # proto_ids sorted by return type then arguments.
        self.proto_list = sorted(
            self.protos, key=lambda p: (self.tidx[p[0]], tuple(self.tidx[x] for x in p[1])))
        if not self.proto_list:
            raise AssertionError("no prototypes")
        self.pidx = {p: i for i, p in enumerate(self.proto_list)}
        # field_ids sorted by class, name, type.
        self.field_list = sorted(
            self.fields, key=lambda f: (self.tidx[f[0]], self.sidx[f[1]], self.tidx[f[2]]))
        self.fidx = {f: i for i, f in enumerate(self.field_list)}
        # method_ids sorted by class, name, proto.
        def mkey(m):
            return (self.tidx[m[0]], self.sidx[m[1]], self.pidx[self.proto(m[2])])

        self.method_list = sorted(self.methods, key=mkey)
        self.midx = {m: i for i, m in enumerate(self.method_list)}
        # class_defs sorted by class type id (the DEX requirement).
        self.classes.sort(key=lambda c: self.tidx[c["name"]])

        # Assemble every body: it only needs the final id maps.
        self.code = {}
        for c in self.classes:
            for name, sig, access, asm in c["methods"]:
                if asm is None:
                    continue
                units = asm.assemble(self)
                tries = []
                for start, end, catch in asm.tries:
                    tries.append((asm.labels[start], asm.labels[end] - asm.labels[start], asm.labels[catch]))
                self.code[(c["name"], name, sig)] = (asm, units, tries)

        self._build_data()

    def _build_data(self):
        ns, nt, np, nf, nm, nc = (len(self.string_list), len(self.type_list), len(self.proto_list),
                                  len(self.field_list), len(self.method_list), len(self.classes))
        self.ids_off = 0x70
        self.type_off = self.ids_off + 4 * ns
        self.proto_off = self.type_off + 4 * nt
        self.field_off = self.proto_off + 12 * np
        self.method_off = self.field_off + 8 * nf
        self.class_off = self.method_off + 8 * nm
        data_off = self.class_off + 32 * nc
        assert data_off % 4 == 0

        buf = bytearray()

        def here():
            return data_off + len(buf)

        def pad4():
            while here() % 4:
                buf.append(0)

        self.str_off = {}
        for s in self.string_list:
            self.str_off[s] = here()
            raw = s.encode("utf-8")
            buf += uleb(len(s)) + raw + b"\x00"

        self.params_off = {}
        proto_offsets = []
        for p in self.proto_list:
            if p[1]:
                pad4()
                proto_offsets.append(here())
                self.params_off[p] = here()
                buf += u32(len(p[1]))
                for ty in p[1]:
                    buf += u16(self.tidx[ty])
            else:
                proto_offsets.append(0)

        # code_items, each 4-byte aligned.
        self.code_off = {}
        code_sections = []
        for c in self.classes:
            for name, sig, access, asm in c["methods"]:
                key = (c["name"], name, sig)
                if key not in self.code:
                    continue
                pad4()
                code_sections.append(here())
                self.code_off[key] = here()
                asm, units, tries = self.code[key]
                body = bytearray()
                body += u16(asm.regs) + u16(asm.ins) + u16(asm.outs) + u16(len(tries))
                body += u32(0) + u32(len(units))
                for u in units:
                    body += u16(u)
                if tries and (len(units) & 1):
                    body += u16(0)
                for start, count, catch in tries:
                    body += u32(start) + u16(count) + u16(0)
                if tries:
                    typed = [(self.tidx[d], asm.labels[label]) for d, label in asm.typed]
                    body += sleb(-len(typed) if typed else 0)
                    for tidx, addr in typed:
                        body += sleb(tidx) + uleb(addr)
                    body += uleb(tries[0][2])
                buf += body

        # class_data, byte aligned.
        self.class_data_off = {}
        class_data_sections = []
        for c in self.classes:
            self.class_data_off[c["name"]] = here()
            class_data_sections.append(here())
            sfields = sorted([f for f in c["static_fields"]], key=lambda f: self.fidx[(c["name"], f[0], f[1])])
            ifields = sorted([f for f in c["instance_fields"]], key=lambda f: self.fidx[(c["name"], f[0], f[1])])
            direct = sorted([m for m in c["methods"] if m[0] == "<init>" or (m[2] & 0x8)],
                            key=lambda m: self.midx[(c["name"], m[0], m[1])])
            virtual = sorted([m for m in c["methods"] if not (m[0] == "<init>" or (m[2] & 0x8))],
                             key=lambda m: self.midx[(c["name"], m[0], m[1])])
            buf += uleb(len(sfields)) + uleb(len(ifields)) + uleb(len(direct)) + uleb(len(virtual))
            prev = 0
            for f in sfields:
                idx = self.fidx[(c["name"], f[0], f[1])]
                buf += uleb(idx - prev) + uleb(0x9)
                prev = idx
            prev = 0
            for f in ifields:
                idx = self.fidx[(c["name"], f[0], f[1])]
                buf += uleb(idx - prev) + uleb(0x1)
                prev = idx
            for group in (direct, virtual):
                prev = 0
                for m in group:
                    idx = self.midx[(c["name"], m[0], m[1])]
                    buf += uleb(idx - prev) + uleb(m[2])
                    buf += uleb(self.code_off.get((c["name"], m[0], m[1]), 0))
                    prev = idx

        # encoded static values, in reverse class_data order.
        self.static_values_off = {}
        static_sections = []
        for c in self.classes:
            sfields = sorted([f for f in c["static_fields"]], key=lambda f: self.fidx[(c["name"], f[0], f[1])])
            if not any(v is not None for _, _, v in sfields):
                continue
            self.static_values_off[c["name"]] = here()
            static_sections.append(here())
            vals = []
            for name, ty, value in sfields:
                if value is None:
                    vals.append(enc_int(0) if ty == "I" else bytes([0x1E]))
                elif ty == "I":
                    vals.append(enc_int(value))
                elif ty == "Ljava/lang/String;":
                    idx = self.sidx[value]
                    vals.append(enc_string(idx))
                else:
                    raise AssertionError((name, ty))
            buf += uleb(len(vals)) + b"".join(vals)

        pad4()
        map_off = here()
        entries = [
            (0x0000, 1, 0),
            (0x0001, ns, self.ids_off),
            (0x0002, nt, self.type_off),
            (0x0003, np, self.proto_off),
            (0x0004, nf, self.field_off),
            (0x0005, nm, self.method_off),
            (0x0006, nc, self.class_off),
            (0x2002, ns, self.str_off[self.string_list[0]]),
        ]
        param_lists = [o for o in proto_offsets if o]
        if param_lists:
            entries.append((0x1001, len(param_lists), param_lists[0]))
        if code_sections:
            entries.append((0x2001, len(code_sections), code_sections[0]))
        entries.append((0x2000, nc, class_data_sections[0]))
        if static_sections:
            entries.append((0x2005, len(static_sections), static_sections[0]))
        entries.append((0x1000, 1, map_off))
        entries.sort(key=lambda e: e[2])
        buf += u32(len(entries))
        for ty, size, off in entries:
            buf += u16(ty) + u16(0) + u32(size) + u32(off)

        self.data = bytes(buf)
        self.data_off = data_off
        self.map_off = map_off
        self.file_size = data_off + len(self.data)

        out = bytearray()
        out += b"dex\n035\x00"
        out += b"\x00" * 4
        out += b"\x00" * 20
        out += u32(self.file_size) + u32(0x70) + u32(0x12345678)
        out += u32(0) + u32(0)
        out += u32(map_off)
        out += u32(ns) + u32(self.ids_off)
        out += u32(nt) + u32(self.type_off)
        out += u32(np) + u32(self.proto_off)
        out += u32(nf) + u32(self.field_off)
        out += u32(nm) + u32(self.method_off)
        out += u32(nc) + u32(self.class_off)
        out += u32(len(self.data)) + u32(data_off)

        for s in self.string_list:
            out += u32(self.str_off[s])
        for d in self.type_list:
            out += u32(self.sidx[d])
        for i, p in enumerate(self.proto_list):
            out += u32(self.sidx[shorty("(" + "".join(p[1]) + ")" + p[0])])
            out += u32(self.tidx[p[0]])
            out += u32(proto_offsets[i])
        for owner, name, ty in self.field_list:
            out += u16(self.tidx[owner]) + u16(self.tidx[ty]) + u32(self.sidx[name])
        for owner, name, sig in self.method_list:
            out += u16(self.tidx[owner]) + u16(self.pidx[self.proto(sig)]) + u32(self.sidx[name])
        for c in self.classes:
            out += u32(self.tidx[c["name"]])
            out += u32(c["access"])
            out += u32(self.tidx[c["super"]] if c["super"] else 0xFFFFFFFF)
            out += u32(0)  # interfaces_off
            out += u32(0xFFFFFFFF)  # source_file_idx
            out += u32(0)  # annotations_off
            out += u32(self.class_data_off[c["name"]])
            out += u32(self.static_values_off.get(c["name"], 0))

        assert len(out) == data_off, (len(out), data_off)
        out += self.data

        # signature covers everything after the signature field; checksum
        # covers everything after the checksum field.
        sig = hashlib.sha1(bytes(out[32:])).digest()
        out[12:32] = sig
        chk = zlib.adler32(bytes(out[12:])) & 0xFFFFFFFF
        out[8:12] = u32(chk)
        self.dex = bytes(out)


def axml_manifest(activity="test.HelloActivity"):
    """A tiny real binary AndroidManifest: package test, one Activity.

    apkmeta.c reads AXML directly (string pool, start/end element chunks).
    Attributes are matched by name here, so no resource-map chunk is needed.
    """
    pkg = "test"
    uri = "http://schemas.android.com/apk/res/android"
    strings = ["name", "package", "versionName", "activity", "application", "manifest",
               "android", uri, pkg, activity, "1.0"]
    idx = {s: i for i, s in enumerate(strings)}
    sdata = bytearray()
    offsets = []
    for text in strings:
        offsets.append(len(sdata))
        raw = text.encode("utf-8")
        # AXML UTF-8 pool: UTF-16 length, then UTF-8 byte length, then bytes+NUL.
        sdata += bytes([len(text), len(raw)]) + raw + b"\x00"
    while (28 + 4 * len(strings) + len(sdata)) % 4:
        sdata += b"\x00"
    strings_start = 28 + 4 * len(strings)
    pool_size = strings_start + len(sdata)
    pool = (u16(0x0001) + u16(28) + u32(pool_size) + u32(len(strings)) + u32(0) + u32(0x100) +
            u32(strings_start) + u32(0) + b"".join(u32(o) for o in offsets) + bytes(sdata))

    def start(name, attrs):
        body = bytearray()
        body += u32(0xFFFFFFFF) + u32(idx[name])
        body += u16(20) + u16(20) + u16(len(attrs)) + u16(0) + u16(0) + u16(0)
        for ns, aname, value in attrs:
            body += u32(0xFFFFFFFF if ns is None else idx[ns])
            body += u32(idx[aname]) + u32(idx[value])
            body += u16(8) + b"\x00" + bytes([0x03]) + u32(idx[value])
        return u16(0x0102) + u16(16) + u32(16 + len(body)) + u32(1) + u32(0xFFFFFFFF) + bytes(body)

    def end(name):
        return (u16(0x0103) + u16(16) + u32(24) + u32(1) + u32(0xFFFFFFFF) + u32(0xFFFFFFFF) +
                u32(idx[name]))

    ns_start = (u16(0x0100) + u16(16) + u32(24) + u32(1) + u32(0xFFFFFFFF) + u32(idx["android"]) +
                u32(idx[uri]))
    ns_end = (u16(0x0101) + u16(16) + u32(24) + u32(1) + u32(0xFFFFFFFF) + u32(idx["android"]) +
              u32(idx[uri]))
    chunks = [bytes(pool), ns_start,
              start("manifest", [(None, "package", pkg), (None, "versionName", "1.0")]),
              start("application", []),
              start("activity", [(uri, "name", activity)]),
              end("activity"), end("application"), end("manifest"), ns_end]
    body = b"".join(chunks)
    total = 8 + len(body)
    return u16(0x0003) + u16(8) + u32(total) + body


def build():
    d = Dex()
    d.t("[Ljava/lang/Object;")
    d.t("[Ljava/lang/String;")

    # HelloActivity.<init>: super() only.
    hello_init = Asm(1, 1, 1)
    hello_init.invoke("direct", (ACT, "<init>", "()V"), [0])
    hello_init.return_void()

    # onCreate: loop to 20, double it, sum {10,20,30,5}, construct Helper and
    # Helper2, call value(3) through Helper on both (the second must override),
    # then throw null and catch it before finishing.
    a = Asm(10, 2, 3)
    a.invoke("super", (ACT, "onCreate", "(Landroid/os/Bundle;)V"), [8, 9])
    a.const4(0, 0)
    a.const16(1, 20)
    a.label("loop")
    a.if_("if-ge", 0, 1, "after")
    a.add8(0, 0, 1)
    a.goto("loop")
    a.label("after")
    a.sput(0, (HELLO, "counter", "I"))

    a.sget(1, (HELLO, "counter", "I"))
    a.const4(2, 2)
    a.mul2(1, 2)
    a.sput(1, (HELLO, "twice", "I"))

    a.const4(1, 4)
    a.newarray("[I", 2, 1)
    a.const4(3, 0)
    a.const16(4, 10)
    a.aput(4, 2, 3)
    a.const16(3, 1)
    a.const16(4, 20)
    a.aput(4, 2, 3)
    a.const4(3, 2)
    a.const16(4, 30)
    a.aput(4, 2, 3)
    a.const4(3, 3)
    a.const4(4, 5)
    a.aput(4, 2, 3)

    a.const4(3, 0)
    a.const4(5, 0)
    a.label("sumloop")
    a.arraylength(4, 2)
    a.if_("if-lt", 3, 4, "sumbody")
    a.goto("sumdone")
    a.label("sumbody")
    a.aget(6, 2, 3)
    a.add2(5, 6)
    a.add8(3, 3, 1)
    a.goto("sumloop")
    a.label("sumdone")
    a.sput(5, (HELLO, "sum", "I"))

    a.newinst(HELPER, 2)
    a.invoke("direct", (HELPER, "<init>", "()V"), [2])
    a.const4(3, 3)
    a.invoke("virtual", (HELPER, "value", "(I)I"), [2, 3])
    a.move_result(4)
    a.sput(4, (HELLO, "helper", "I"))

    a.newinst(HELPER2, 2)
    a.invoke("direct", (HELPER2, "<init>", "()V"), [2])
    a.const4(3, 3)
    a.invoke("virtual", (HELPER, "value", "(I)I"), [2, 3])
    a.move_result(4)
    a.sput(4, (HELLO, "helper2", "I"))

    # filled-new-array of a wide type: the four register words are two long
    # elements, not four elements.
    a.const_wide16(1, 7)
    a.const_wide16(3, 9)
    a.filled_range("[J", 0, 1, 4)
    a.move_result_object(0)
    a.arraylength(5, 0)
    a.sput(5, (HELLO, "longCount", "I"))
    a.const4(5, 1)
    a.aget_wide(0, 0, 5)
    a.sput_wide(0, (HELLO, "longSecond", "J"))

    # A long parameter takes two registers: the invoke must count words, not
    # parameters. wide(41) returns 42. The receiver is v6 because the wide
    # array above used v1-v4 and v2 held the previous receiver.
    a.newinst(HELPER, 6)
    a.invoke("direct", (HELPER, "<init>", "()V"), [6])
    a.const_wide16(3, 41)
    a.invoke("virtual", (HELPER, "wide", "(J)J"), [6, 3, 4])
    a.move_result_wide(0)
    a.sput(0, (HELLO, "wideSum", "J"))

    # int-to-byte sign-extends: 255 becomes -1.
    a.const16(1, 255)
    a.int_to_byte(2, 1)
    a.sput(2, (HELLO, "signByte", "I"))

    # 1/0 (/2addr) throws; the catch handler is the only place caughtDiv is
    # set. The instruction after the division (sput wrong) must not run after
    # the throw moves pc to the handler. The handler then runs a second try
    # whose null throw must pick the typed NullPointerException handler, not
    # the catch-all that sits after it in the same encoded handler.
    a.label("try_start")
    a.const4(1, 0)
    a.div2(1, 1)
    a.sput(1, (HELLO, "wrong", "I"))
    a.goto("after_div")
    a.label("try_end")
    a.label("catch")
    a.const4(1, 1)
    a.sput(1, (HELLO, "caught", "I"))
    a.sput(1, (HELLO, "caughtDiv", "I"))
    a.goto("try2_start")
    a.label("after_div")
    a.goto("finish")
    a.label("try2_start")
    a.const4(1, 0)
    a.throw(1)
    a.label("try2_end")
    a.goto("finish")
    a.label("typed")
    a.const4(1, 1)
    a.sput(1, (HELLO, "typedCaught", "I"))

    # Malformed bytecode the interpreter must reject, and each error must be
    # catchable by this Java method rather than escaping or spinning.
    a.label("bad35_start")
    a.invoke_bad_count("virtual", (HELLO, "counter", "()I"), [8], 6)
    a.label("bad35_end")
    a.label("badarr_start")
    a.newarray("[V", 0, 1)  # invalid element type: no array, no JNI exception
    a.label("badarr_end")
    a.label("badop_start")
    a.unsupported(0x3e)  # unused opcode: UnsupportedOperationException
    a.label("badop_end")
    a.label("clinit1_start")
    a.sget(0, (BOOM, "x", "I"))  # <clinit> throws NullPointerException
    a.label("clinit1_end")
    a.label("clinit2_start")
    a.sget(0, (BOOM, "x", "I"))  # a failed <clinit> is now NoClassDefFoundError
    a.label("clinit2_end")
    a.goto("finish")

    a.label("count_handler")
    a.const4(1, 1)
    a.sput(1, (HELLO, "badCount", "I"))
    a.goto("badarr_start")
    a.label("array_handler")
    a.const4(1, 1)
    a.sput(1, (HELLO, "badArray", "I"))
    a.goto("badop_start")
    a.label("opcode_handler")
    a.const4(1, 1)
    a.sput(1, (HELLO, "badOpcode", "I"))
    a.goto("clinit1_start")
    a.label("clinit_handler")
    a.const4(1, 1)
    a.sput(1, (HELLO, "clinitFirst", "I"))
    a.goto("clinit2_start")
    a.label("clinit2_handler")
    a.const4(1, 1)
    a.sput(1, (HELLO, "clinitSecond", "I"))
    a.goto("checks")

    # A String[] is also an Object[]; the type check must not treat the array
    # hierarchy as an ordinary class chain.
    a.label("checks")
    a.const4(1, 1)
    a.newarray("[Ljava/lang/String;", 2, 1)
    a.check_cast(2, "[Ljava/lang/Object;")
    a.arraylength(3, 2)
    a.sput(3, (HELLO, "arrayCast", "I"))

    # A framework static call: its method_id carries no access flags, so only
    # invoke-static itself says there is no receiver to expect.
    a.sget_object(1, (HELLO, "msg", STR))
    a.invoke("static", (SYS, "getProperty", "(Ljava/lang/String;)Ljava/lang/String;"), [1])
    a.move_result_object(1)
    a.const4(2, 1)
    a.sput(2, (HELLO, "staticCall", "I"))

    # Activity.getPackageManager() and PackageManager.getPackageInfo() used to
    # resolve to nothing, so the real app's first version check hit a null and
    # threw. Exercise the whole shape here, without needing a framework object.
    a.invoke("virtual", (ACT, "getPackageName", "()Ljava/lang/String;"), [8])
    a.move_result_object(0)
    a.const4(1, 0)
    a.invoke("virtual", (PM, "getPackageInfo", "(Ljava/lang/String;I)Landroid/content/pm/PackageInfo;"), [0, 0, 1])
    a.move_result_object(0)
    a.const4(1, 1)
    a.sput(1, (HELLO, "pmOk", "I"))

    # filled-new-array/range takes an 8-bit register count, unlike the 35c
    # form's five-register limit. Six words must build a six-element array.
    a.const4(0, 1)
    a.const4(1, 2)
    a.const4(2, 3)
    a.const4(3, 4)
    a.const4(4, 5)
    a.const4(5, 6)
    a.filled_range("[I", 6, 0, 6)
    a.move_result_object(6)
    a.arraylength(7, 6)
    a.sput(7, (HELLO, "rangeCount", "I"))

    # packed-switch: selecting case 2 must read a payload whose unit count is
    # 4 + 2*size, not twice that.
    a.const4(0, 2)
    a.packed_switch(0, [(0, "sw0"), (1, "sw1"), (2, "sw2")])
    a.const16(1, 99)
    a.sput(1, (HELLO, "switchHit", "I"))
    a.goto("swdone")
    a.label("sw0")
    a.const4(1, 10)
    a.sput(1, (HELLO, "switchHit", "I"))
    a.goto("swdone")
    a.label("sw1")
    a.const4(1, 11)
    a.sput(1, (HELLO, "switchHit", "I"))
    a.goto("swdone")
    a.label("sw2")
    a.const16(1, 20)
    a.sput(1, (HELLO, "switchHit", "I"))
    a.goto("swdone")
    a.label("swdone")

    # java.util.HashSet's contract lives in SetCheck.run(): onCreate's 16-bit
    # branches are already at their range limit.
    a.const4(0, 0)
    a.invoke("static", (SETCHECK, "run", "(I)V"), [0])

    a.label("finish")
    a.invoke("virtual", (ACT, "finish", "()V"), [8])
    a.return_void()
    a.tries.append(("try_start", "try_end", "catch"))
    a.tries.append(("try2_start", "try2_end", "catch"))
    a.tries.append(("bad35_start", "bad35_end", "count_handler"))
    a.tries.append(("badarr_start", "badarr_end", "array_handler"))
    a.tries.append(("badop_start", "badop_end", "opcode_handler"))
    a.tries.append(("clinit1_start", "clinit1_end", "clinit_handler"))
    a.tries.append(("clinit2_start", "clinit2_end", "clinit2_handler"))
    a.typed.append(("Ljava/lang/NullPointerException;", "typed"))
    a.typed.append(("Ljava/lang/VerifyError;", "count_handler"))
    a.typed.append(("Ljava/lang/IllegalArgumentException;", "array_handler"))
    a.typed.append(("Ljava/lang/UnsupportedOperationException;", "opcode_handler"))
    a.typed.append(("Ljava/lang/NoClassDefFoundError;", "clinit2_handler"))
    a.typed.append(("Ltest/BoomError;", "clinit_handler"))

    helper_init = Asm(2, 1, 1)
    helper_init.invoke("direct", (OBJ, "<init>", "()V"), [1])
    helper_init.const4(0, 4)
    helper_init.iput(0, 1, (HELPER, "base", "I"))
    helper_init.return_void()

    helper_value = Asm(4, 2, 0)
    helper_value.iget(0, 2, (HELPER, "base", "I"))
    helper_value.add_int(1, 0, 3)
    helper_value.return_(1)

    helper2_init = Asm(1, 1, 1)
    helper2_init.invoke("direct", (HELPER, "<init>", "()V"), [0])
    helper2_init.return_void()

    helper2_value = Asm(4, 2, 0)
    helper2_value.iget(0, 2, (HELPER, "base", "I"))
    helper2_value.add_int(1, 0, 3)
    helper2_value.add8(1, 1, 1)
    helper2_value.return_(1)

    # <clinit> throws its own BoomError, so the first sget catches that; every
    # later use must throw NoClassDefFoundError instead of reading the field.
    boomerr_init = Asm(1, 1, 1)
    boomerr_init.invoke("direct", (RTE, "<init>", "()V"), [0])
    boomerr_init.return_void()
    boom_clinit = Asm(1, 0, 0)
    boom_clinit.newinst(BOOMERR, 0)
    boom_clinit.invoke("direct", (BOOMERR, "<init>", "()V"), [0])
    boom_clinit.throw(0)

    # wide(J)J: registers are v0,v1 scratch, receiver v2, argument v3,v4.
    helper_wide = Asm(5, 3, 0)
    helper_wide.const_wide16(0, 1)
    helper_wide.add_long2(3, 0)
    helper_wide.return_wide(3)

    d.add_class(HELLO, ACT, 1, [
        ("counter", "I", None),
        ("twice", "I", None),
        ("sum", "I", None),
        ("helper", "I", None),
        ("helper2", "I", None),
        ("wideSum", "J", None),
        ("longCount", "I", None),
        ("longSecond", "J", None),
        ("signByte", "I", None),
        ("wrong", "I", None),
        ("caught", "I", None),
        ("caughtDiv", "I", None),
        ("typedCaught", "I", None),
        ("badCount", "I", None),
        ("badArray", "I", None),
        ("badOpcode", "I", None),
        ("clinitFirst", "I", None),
        ("clinitSecond", "I", None),
        ("arrayCast", "I", None),
        ("staticCall", "I", None),
        ("pmOk", "I", None),
        ("setSize", "I", None),
        ("setHas", "I", None),
        ("setDup", "I", None),
        ("setRemove", "I", None),
        ("setEmpty", "I", None),
        ("setBoxed", "I", None),
        ("setIterHas", "I", None),
        ("setIterDone", "I", None),
        ("setCleared", "I", None),
        ("setClearEmpty", "I", None),
        ("setExhaust", "I", None),
        ("rangeCount", "I", None),
        ("switchHit", "I", None),
        ("seed", "I", 42),
        ("msg", STR, "hi"),
    ], [], [
        ("<init>", "()V", 0x10001, hello_init),
        ("onCreate", "(Landroid/os/Bundle;)V", 0x1, a),
    ])
    d.add_class(HELPER, OBJ, 1, [], [("base", "I")], [
        ("<init>", "()V", 0x10001, helper_init),
        ("value", "(I)I", 0x1, helper_value),
        ("wide", "(J)J", 0x1, helper_wide),
    ])
    d.add_class(HELPER2, HELPER, 1, [], [], [
        ("<init>", "()V", 0x10001, helper2_init),
        ("value", "(I)I", 0x1, helper2_value),
    ])
    d.add_class(BOOM, OBJ, 1, [("x", "I", None)], [], [
        ("<clinit>", "()V", 0x8, boom_clinit),
    ])
    d.add_class(BOOMERR, RTE, 1, [], [], [
        ("<init>", "()V", 0x10001, boomerr_init),
    ])

    # An activity whose constructor throws: onCreate must never run. The
    # runner must return non-zero at once rather than pumping for its timeout.
    ctor_init = Asm(2, 1, 1)
    ctor_init.invoke("direct", (ACT, "<init>", "()V"), [1])
    ctor_init.newinst(BOOMERR, 0)
    ctor_init.invoke("direct", (BOOMERR, "<init>", "()V"), [0])
    ctor_init.throw(0)
    ctor_oncreate = Asm(3, 2, 0)
    ctor_oncreate.const4(0, 1)
    ctor_oncreate.sput(0, (CTORTHROW, "onCreateRan", "I"))
    ctor_oncreate.return_void()
    d.add_class(CTORTHROW, ACT, 1, [("onCreateRan", "I", None)], [], [
        ("<init>", "()V", 0x10001, ctor_init),
        ("onCreate", "(Landroid/os/Bundle;)V", 0x1, ctor_oncreate),
    ])

    # An activity whose onCreate throws: the launch ends non-zero, at once.
    nthrow_init = Asm(1, 1, 1)
    nthrow_init.invoke("direct", (ACT, "<init>", "()V"), [0])
    nthrow_init.return_void()
    nthrow_oncreate = Asm(3, 2, 0)
    nthrow_oncreate.const4(0, 1)
    nthrow_oncreate.sput(0, (ONTHROW, "onCreateRan", "I"))
    nthrow_oncreate.newinst(BOOMERR, 1)
    nthrow_oncreate.invoke("direct", (BOOMERR, "<init>", "()V"), [1])
    nthrow_oncreate.throw(1)
    d.add_class(ONTHROW, ACT, 1, [("onCreateRan", "I", None)], [], [
        ("<init>", "()V", 0x10001, nthrow_init),
        ("onCreate", "(Landroid/os/Bundle;)V", 0x1, nthrow_oncreate),
    ])

    # SetCheck.run(): duplicate add, remove, isEmpty and boxed-value equality
    # on the same HashSet the activity already constructed.
    setcheck = Asm(8, 1, 4)
    setcheck.sget_object(0, (HELLO, "msg", STR))
    setcheck.newinst("Ljava/util/HashSet;", 1)
    setcheck.invoke("direct", ("Ljava/util/HashSet;", "<init>", "()V"), [1])
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "add", "(Ljava/lang/Object;)Z"), [1, 0])
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "size", "()I"), [1])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setSize", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "contains", "(Ljava/lang/Object;)Z"), [1, 0])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setHas", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "add", "(Ljava/lang/Object;)Z"), [1, 0])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setDup", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "remove", "(Ljava/lang/Object;)Z"), [1, 0])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setRemove", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "isEmpty", "()Z"), [1])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setEmpty", "I"))
    setcheck.const4(0, 7)
    setcheck.invoke("static", ("Ljava/lang/Integer;", "valueOf", "(I)Ljava/lang/Integer;"), [0])
    setcheck.move_result_object(3)
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "add", "(Ljava/lang/Object;)Z"), [1, 3])
    setcheck.const4(0, 7)
    setcheck.invoke("static", ("Ljava/lang/Integer;", "valueOf", "(I)Ljava/lang/Integer;"), [0])
    setcheck.move_result_object(4)
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "contains", "(Ljava/lang/Object;)Z"), [1, 4])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setBoxed", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "iterator", "()Ljava/util/Iterator;"), [1])
    setcheck.move_result_object(5)
    setcheck.invoke("virtual", ("Ljava/util/HashSet$Iterator;", "hasNext", "()Z"), [5])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setIterHas", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet$Iterator;", "next", "()Ljava/lang/Object;"), [5])
    setcheck.move_result_object(3)
    setcheck.invoke("virtual", ("Ljava/util/HashSet$Iterator;", "hasNext", "()Z"), [5])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setIterDone", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "clear", "()V"), [1])
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "size", "()I"), [1])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setCleared", "I"))
    setcheck.invoke("virtual", ("Ljava/util/HashSet;", "isEmpty", "()Z"), [1])
    setcheck.move_result(2)
    setcheck.sput(2, (HELLO, "setClearEmpty", "I"))
    setcheck.const4(0, 0)
    setcheck.invoke("static", (SETCHECK, "exhaust", "(I)V"), [0])
    setcheck.return_void()
    # An exhausted iterator must throw NoSuchElementException, caught here.
    exhaust = Asm(4, 1, 2)
    exhaust.newinst("Ljava/util/HashSet;", 0)
    exhaust.invoke("direct", ("Ljava/util/HashSet;", "<init>", "()V"), [0])
    exhaust.invoke("virtual", ("Ljava/util/HashSet;", "iterator", "()Ljava/util/Iterator;"), [0])
    exhaust.move_result_object(1)
    exhaust.label("try")
    exhaust.invoke("virtual", ("Ljava/util/HashSet$Iterator;", "next", "()Ljava/lang/Object;"), [1])
    exhaust.move_result_object(3)
    exhaust.label("end")
    exhaust.const4(2, 0)
    exhaust.sput(2, (HELLO, "setExhaust", "I"))
    exhaust.return_void()
    exhaust.label("handler")
    exhaust.const4(2, 1)
    exhaust.sput(2, (HELLO, "setExhaust", "I"))
    exhaust.return_void()
    exhaust.tries.append(("try", "end", "handler"))
    d.add_class(SETCHECK, OBJ, 1, [], [], [
        ("run", "(I)V", 0x9, setcheck),
        ("exhaust", "(I)V", 0x9, exhaust),
    ])
    d.finish()
    return d.dex


def main(argv):
    if len(argv) not in (2, 3):
        sys.stderr.write("usage: mkdex.py OUT.apk [launcher.activity]\n")
        return 2
    dex = build()
    manifest = axml_manifest(argv[2] if len(argv) == 3 else "test.HelloActivity")
    with zipfile.ZipFile(argv[1], "w", zipfile.ZIP_STORED) as z:
        z.writestr("AndroidManifest.xml", manifest)
        z.writestr("classes.dex", dex)
    print("mkdex: %s (%d bytes of classes.dex, %d of AndroidManifest.xml)" %
          (argv[1], len(dex), len(manifest)))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
