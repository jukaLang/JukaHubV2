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
GREETER = "Ltest/Greeter;"
OTHER = "Ltest/Other;"
IMPL = "Ltest/Impl;"
ALIST = "Ljava/util/ArrayList;"
HELPER = "Ltest/Helper;"
HELPER2 = "Ltest/Helper2;"
SETCHECK = "Ltest/SetCheck;"
BOOM = "Ltest/Boom;"
BOOMERR = "Ltest/BoomError;"
RTE = "Ljava/lang/RuntimeException;"
CTORTHROW = "Ltest/CtorThrowActivity;"
ONTHROW = "Ltest/OnCreateThrowActivity;"
CONCAT = "Ltest/Concat;"
SCF = "Ljava/lang/invoke/StringConcatFactory;"
LMF = "Ljava/lang/invoke/LambdaMetafactory;"
LOOKUP = "Ljava/lang/invoke/MethodHandles$Lookup;"
MTYPE = "Ljava/lang/invoke/MethodType;"
MHANDLE = "Ljava/lang/invoke/MethodHandle;"
CALLSITE = "Ljava/lang/invoke/CallSite;"
LMF_SIG = ("(" + LOOKUP + "Ljava/lang/String;" + MTYPE + MTYPE + MHANDLE + MTYPE + ")" + CALLSITE)
ALT_SIG = ("(" + LOOKUP + "Ljava/lang/String;" + MTYPE + MTYPE + MHANDLE + MTYPE +
           "[Ljava/lang/Object;)" + CALLSITE)
OP = "Ltest/Op;"
TEXTS = "Ltest/Texts;"
COUNTER = "Ltest/Counter;"
LAMBDAS = "Ltest/Lambdas;"
RUNNABLE = "Ljava/lang/Runnable;"
FUNCTION = "Ljava/util/function/Function;"
INTEGER = "Ljava/lang/Integer;"
MATH = "Ljava/lang/Math;"
RANDOM = "Ljava/util/Random;"
DATE = "Ljava/util/Date;"
INTENT = "Landroid/content/Intent;"
HMAP = "Ljava/util/HashMap;"
SYSTEM = "Ljava/lang/System;"
SB = "Ljava/lang/StringBuilder;"
SBUF = "Ljava/lang/StringBuffer;"
LIST = "Ljava/util/ArrayList;"
SET = "Ljava/util/Set;"
COLL = "Ljava/util/Collection;"
ITER = "Ljava/util/Iterator;"
MAP = "Ljava/util/Map;"
INTBOX = "Ljava/lang/Integer;"
LONGBOX = "Ljava/lang/Long;"
DBLBOX = "Ljava/lang/Double;"
FLTBOX = "Ljava/lang/Float;"
BOOLBOX = "Ljava/lang/Boolean;"
LOCALE = "Ljava/util/Locale;"
TRAP = "Ltest/Trap;"
MAPS = "Ltest/Maps;"
MAPENTRY = "Ljava/util/Map$Entry;"
STARTUP = "Ltest/Startup;"
PRINTSTREAM = "Ljava/io/PrintStream;"
ARRAYS = "Ljava/util/Arrays;"
CHARACTER = "Ljava/lang/Character;"
OBJECTS = "Ljava/util/Objects;"
VECTOR = "Ljava/util/Vector;"
STACK = "Ljava/util/Stack;"
PROPS = "Ljava/util/Properties;"
STRTOK = "Ljava/util/StringTokenizer;"
PATTERN = "Ljava/util/regex/Pattern;"
MATCHER = "Ljava/util/regex/Matcher;"
BAOS = "Ljava/io/ByteArrayOutputStream;"
BAIS = "Ljava/io/ByteArrayInputStream;"
SR = "Ljava/io/StringReader;"
SW = "Ljava/io/StringWriter;"
BR = "Ljava/io/BufferedReader;"
BW = "Ljava/io/BufferedWriter;"
FIS = "Ljava/io/FileInputStream;"
FOS = "Ljava/io/FileOutputStream;"
ISR = "Ljava/io/InputStreamReader;"
OSW = "Ljava/io/OutputStreamWriter;"
PW = "Ljava/io/PrintWriter;"
TZ = "Ljava/util/TimeZone;"
CAL = "Ljava/util/Calendar;"
SDF = "Ljava/text/SimpleDateFormat;"
DIS = "Ljava/io/DataInputStream;"
DOS = "Ljava/io/DataOutputStream;"
RAF = "Ljava/io/RandomAccessFile;"
BI = "Ljava/math/BigInteger;"
DF = "Ljava/text/DateFormat;"
COLLECTIONS = "Ljava/util/Collections;"
COMPARATOR = "Ljava/util/Comparator;"
LINKEDLIST = "Ljava/util/LinkedList;"

# The call sites Java 8 code compiled by D8 uses for string concat: the
# recipe form (\u0001 is an argument, \u0002 a constant) and makeConcat (every
# argument in order).
SITE_RECIPE = ((SCF, "makeConcatWithConstants",
                "(" + LOOKUP + "Ljava/lang/String;" + MTYPE +
                "Ljava/lang/String;[Ljava/lang/Object;)" + CALLSITE),
               "makeConcatWithConstants", "(Ljava/lang/String;)Ljava/lang/String;",
               ("str", "s=\u0001 n=\u0002"), ("int", 7))
SITE_CONCAT = ((SCF, "makeConcat",
                "(" + LOOKUP + "Ljava/lang/String;" + MTYPE + ")" + CALLSITE),
               "makeConcat", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;")

# LambdaMetafactory call sites, the shapes D8 emits for lambdas and method
# references: a no-capture Runnable (a static method), a captured argument
# (x -> add(base, x), int base), a captured instance (counter::bump, the
# receiver captured), and an unbound instance method reference
# (String::length as Function<String, Integer>, a boxing adaptation).
SITE_TICK = ((LMF, "metafactory", LMF_SIG), "run", "()Ljava/lang/Runnable;",
             ("mtype", "()V"), ("mhandle", 4, (LAMBDAS, "tick", "()V")),
             ("mtype", "()V"))
SITE_ADD = ((LMF, "metafactory", LMF_SIG), "apply", "(I)Ltest/Op;",
            ("mtype", "(I)I"), ("mhandle", 4, (LAMBDAS, "add", "(II)I")),
            ("mtype", "(I)I"))
SITE_BUMP = ((LMF, "metafactory", LMF_SIG), "run", "(Ltest/Counter;)Ljava/lang/Runnable;",
             ("mtype", "()V"), ("mhandle", 5, (COUNTER, "bump", "()V")),
             ("mtype", "()V"))
SITE_LENGTH = ((LMF, "metafactory", LMF_SIG), "apply", "()Ljava/util/function/Function;",
               ("mtype", "(Ljava/lang/Object;)Ljava/lang/Object;"),
               ("mhandle", 5, ("Ljava/lang/String;", "length", "()I")),
               ("mtype", "(Ljava/lang/String;)Ljava/lang/Integer;"))
# altMetafactory's serializable-marker form cannot be honoured; the call
# site must stay a catchable UnsupportedOperationException.
SITE_LAMBDA = ((LMF, "altMetafactory", ALT_SIG), "run", "()Ljava/lang/Runnable;",
               ("mtype", "()V"), ("mhandle", 4, (LAMBDAS, "tick", "()V")),
               ("mtype", "()V"), ("int", 1))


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
    # value_arg is the index's byte length minus one, so the index is written
    # as plain little-endian bytes, not a uleb128: a 137 whose continuation
    # byte the reader would take for the next item's type breaks the array.
    if idx <= 0xFF:
        return bytes([0x17, idx])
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
    RANGE_KINDS = {"virtual": 0x74, "super": 0x75, "direct": 0x76, "static": 0x77, "interface": 0x78}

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
        self.fill_payloads = []  # fill-array-data payloads, placed after the code
        self.fill_addrs = []

    def label(self, name):
        self.ops.append(("label", name))

    def const4(self, r, lit):
        """const/4: the literal really is four bits, so a wider one cannot
        be spelled this way and is a fixture bug, not a silent truncation."""
        if not -8 <= lit <= 7:
            raise AssertionError("const/4 literal out of range: %r" % (lit,))
        self.ops.append(("const4", r, lit))

    def const16(self, r, lit):
        self.ops.append(("const16", r, lit))

    def sget(self, r, field):
        self.ops.append(("sget", r, field))

    def sget_wide(self, r, field):
        """sget-wide: a static double (Math.PI), not the 32-bit sget."""
        self.ops.append(("sget_wide", r, field))

    def const32(self, r, lit):
        """const: a 32-bit literal; a float's bits load this way."""
        self.ops.append(("const32", r, lit))

    def int_to_double(self, dest, src):
        self.ops.append(("int_to_double", dest, src))

    def mul_double(self, a, b):
        self.ops.append(("mul_double", a, b))

    def div_double(self, a, b):
        self.ops.append(("div_double", a, b))

    def neg_double(self, r):
        self.ops.append(("neg_double", r))

    def mul_float(self, a, b):
        self.ops.append(("mul_float", a, b))

    def sget_object(self, r, field):
        self.ops.append(("sget_object", r, field))

    def sput(self, r, field):
        self.ops.append(("sput", r, field))

    def sput_object(self, r, field):
        self.ops.append(("sput_object", r, field))

    def const_string(self, r, text):
        self.ops.append(("const_string", r, text))

    def invoke_custom(self, site, regs):
        """invoke-custom 35c: site is a call site key, regs the argument words."""
        assert 0 <= len(regs) <= 5
        self.ops.append(("invoke_custom", site, tuple(regs)))

    def iget(self, dest, obj, field):
        self.ops.append(("iget", dest, obj, field))

    def iget_object(self, dest, obj, field):
        """iget-object: a reference field, not the 32-bit iget."""
        self.ops.append(("iget_object", dest, obj, field))

    def iput(self, val, obj, field):
        self.ops.append(("iput", val, obj, field))

    def iput_object(self, val, obj, field):
        """iput-object: a reference field, not the 32-bit iput."""
        self.ops.append(("iput_object", val, obj, field))

    def newinst(self, desc, r):
        self.ops.append(("newinst", desc, r))

    def newarray(self, desc, dest, size):
        self.ops.append(("newarray", desc, dest, size))

    def check_cast(self, r, desc):
        self.ops.append(("check_cast", r, desc))

    def fill_array(self, reg, values):
        """fill-array-data: the values are one payload at the end of the
        method, where dx puts them, not next to the instruction. Execution
        continues with the instruction that follows this one."""
        self.ops.append(("fill_array", reg, tuple(values)))
        self.fill_payloads.append(tuple(values))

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

    def aget_object(self, dest, arr, idx):
        """aget-object: an object reference, not the 32-bit aget."""
        self.ops.append(("aget_object", dest, arr, idx))

    def aput(self, val, arr, idx):
        self.ops.append(("aput", val, arr, idx))

    def aput_int(self, val, arr, idx):
        """aput: an int[] element, not the aput-object form."""
        self.ops.append(("aput_int", val, arr, idx))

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

    def const_wide32(self, r, lit):
        self.ops.append(("const_wide32", r, lit))

    def move_wide(self, a, b):
        self.ops.append(("move_wide", a, b))

    def int_to_byte(self, dest, src):
        self.ops.append(("int_to_byte", dest, src))

    def int_to_long(self, dest, src):
        self.ops.append(("int_to_long", dest, src))

    def long_to_int(self, dest, src):
        self.ops.append(("long_to_int", dest, src))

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
        assert 0 <= len(regs) <= 5
        self.ops.append(("invoke", kind, method, tuple(regs)))

    def raw(self, units):
        """Two code units written as-is (an encoding the builder lacks)."""
        self.ops.append(("units", list(units)))

    def invoke_range(self, kind, method, first, count):
        """invoke-*/range 3rc: AA word count from register BBBB (CCCC)."""
        assert 0 <= count <= 255
        self.ops.append(("invoke_range", kind, method, first, count))

    def instance_of(self, dest, src, desc):
        """instance-of 22c: dest = src instanceof desc."""
        self.ops.append(("instance_of", dest, src, desc))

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
            "iget": 2, "iput": 2, "iget_object": 2, "iput_object": 2, "newinst": 2, "newarray": 2,
            "arraylength": 1, "aget": 2, "aput": 2, "add2": 1, "mul2": 1,
            "aget_object": 2,
            "addint": 2, "add8": 2, "invoke": 3, "move_result": 1, "throw": 1,
            "return_void": 1, "return": 1, "if": 2, "goto": 2,
            "const_wide16": 2, "const_wide32": 3, "move_wide": 1, "int_to_byte": 1, "div_int": 2, "div2": 1, "add_long2": 1,
            "move_result_wide": 1, "return_wide": 1, "filled_range": 3, "aget_wide": 2,
            "int_to_long": 1, "long_to_int": 1,
            "sput_wide": 2, "move_result_object": 1, "unsupported": 1,
            "check_cast": 2, "packed_switch": 3, "fill_array": 3,
            "const_string": 2, "sput_object": 2, "invoke_custom": 3,
            "sget_wide": 2, "const32": 3, "int_to_double": 1,
            "mul_double": 1, "div_double": 1, "neg_double": 1, "mul_float": 1,
            "aput_int": 2, "invoke_range": 3, "instance_of": 2, "units": 2,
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
        for values in self.fill_payloads:
            if addr & 1:
                addr += 1
            addr += 4 + 2 * len(values)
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
            elif name == "sget_wide":
                units += [0x61 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "const32":
                units += [0x14 | (op[1] << 8), op[2] & 0xFFFF, (op[2] >> 16) & 0xFFFF]
            elif name == "int_to_double":
                units.append(0x83 | (op[1] << 8) | (op[2] << 12))
            elif name == "mul_double":
                units.append(0xCD | (op[1] << 8) | (op[2] << 12))
            elif name == "div_double":
                units.append(0xCE | (op[1] << 8) | (op[2] << 12))
            elif name == "neg_double":
                units.append(0x80 | (op[1] << 8) | (op[1] << 12))
            elif name == "mul_float":
                units.append(0xC8 | (op[1] << 8) | (op[2] << 12))
            elif name == "sput_object":
                units += [0x69 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "const_string":
                units += [0x1A | (op[1] << 8), dex.sidx[op[2]]]
            elif name == "invoke_custom":
                site, regs = op[1], op[2]
                count = len(regs)
                g = regs[4] if len(regs) == 5 else 0
                padded = tuple(regs) + (0,) * (4 - len(regs))
                units += [0xFC | (g << 8) | (count << 12), dex.csidx[site],
                          padded[0] | (padded[1] << 4) | (padded[2] << 8) | (padded[3] << 12)]
            elif name == "sput":
                units += [0x67 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "iget":
                units += [0x52 | (op[1] << 8) | (op[2] << 12), dex.fidx[op[3]]]
            elif name == "iget_object":
                units += [0x54 | (op[1] << 8) | (op[2] << 12), dex.fidx[op[3]]]
            elif name == "iput":
                units += [0x59 | (op[1] << 8) | (op[2] << 12), dex.fidx[op[3]]]
            elif name == "iput_object":
                units += [0x5b | (op[1] << 8) | (op[2] << 12), dex.fidx[op[3]]]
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
            elif name == "fill_array":
                self.fill_addrs.append(addr)
                units += [0x26 | (op[1] << 8), 0, 0]
            elif name == "arraylength":
                units.append(0x21 | (op[1] << 8) | (op[2] << 12))
            elif name == "filled_range":
                # 3rc is AA|op BBBB CCCC: the type index comes before the
                # first register, not after it.
                units += [0x25 | (op[4] << 8), dex.tidx[op[1]], op[3]]
            elif name == "aget_wide":
                units += [0x45 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "sput_wide":
                units += [0x68 | (op[1] << 8), dex.fidx[op[2]]]
            elif name == "move_result_object":
                units.append(0x0C | (op[1] << 8))
            elif name == "aget":
                units += [0x44 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "aget_object":
                units += [0x46 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "aput":
                units += [0x4D | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "aput_int":
                units += [0x4B | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "add2":
                units.append(0xB0 | (op[1] << 8) | (op[2] << 12))
            elif name == "mul2":
                units.append(0xB2 | (op[1] << 8) | (op[2] << 12))
            elif name == "addint":
                units += [0x90 | (op[1] << 8), op[2] | (op[3] << 8)]
            elif name == "add8":
                # 22b is AA|op CC|BB: the signed literal is the second
                # unit's high byte (CC) and the source register its low byte
                # (BB), so the two are not the same byte.
                units += [0xD8 | (op[1] << 8), op[2] | ((op[3] & 0xFF) << 8)]
            elif name == "const_wide16":
                units += [0x16 | (op[1] << 8), op[2] & 0xFFFF]
            elif name == "const_wide32":
                lit = op[2] & 0xFFFFFFFF
                units += [0x17 | (op[1] << 8), lit & 0xFFFF, lit >> 16]
            elif name == "move_wide":
                units.append(0x04 | (op[1] << 8) | (op[2] << 12))
            elif name == "int_to_byte":
                # 0x84 is long-to-int and 0x8d is int-to-byte; the old value
                # made the sign-extension check read a garbage wide value.
                units.append(0x8D | (op[1] << 8) | (op[2] << 12))
            elif name == "int_to_long":
                units.append(0x81 | (op[1] << 8) | (op[2] << 12))
            elif name == "long_to_int":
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
            elif name == "units":
                units.extend(op[1])
            elif name == "invoke_range":
                kind, method, first, count = op[1], op[2], op[3], op[4]
                units += [self.RANGE_KINDS[kind] | (count << 8), dex.midx[method], first]
            elif name == "instance_of":
                units += [0x20 | (op[1] << 8) | (op[2] << 12), dex.tidx[op[3]]]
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
                # goto/16 always: onCreate is long enough that the 8-bit form
                # would run out of range between the checks and finish().
                target = self.labels[op[1]] - addr
                assert -0x8000 <= target <= 0x7FFF, "goto offset out of range"
                units += [0x29, target & 0xFFFF]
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
        for i, values in enumerate(self.fill_payloads):
            if len(units) & 1:
                units.append(0)
            payload_addr = len(units)
            fill_addr = self.fill_addrs[i]
            off = (payload_addr - fill_addr) & 0xFFFFFFFF
            units[fill_addr + 1] = off & 0xFFFF
            units[fill_addr + 2] = (off >> 16) & 0xFFFF
            units += [0x0300, 4, len(values) & 0xFFFF, (len(values) >> 16) & 0xFFFF]
            for v in values:
                units += [v & 0xFFFF, (v >> 16) & 0xFFFF]
        assert len(units) == size, (len(units), size)
        return units


class Dex:
    def __init__(self):
        self.strings = set()
        self.types = set()
        self.protos = set()
        self.fields = set()
        self.methods = set()
        self.call_sites = set()
        self.handles = set()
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

    def callsite(self, key):
        """A call_site_item: (bootstrap method key, name, method type, *constants).

        A constant is ("str", text) for a String, ("int", value),
        ("mtype", sig) for a method type, or ("mhandle", handle type,
        method key) for a method handle; the bootstrap is a method key that
        becomes an invoke-static method handle.
        """
        bootstrap, name, sig = key[0], key[1], key[2]
        self.method(bootstrap)
        self.s(name)
        self.proto(sig)
        for c in key[3:]:
            if c[0] == "str":
                self.s(c[1])
            elif c[0] == "mtype":
                self.proto(c[1])
            elif c[0] == "mhandle":
                self.method(c[2])
                self.handles.add((c[1], c[2]))
            else:
                assert c[0] == "int", c
        self.handles.add((4, bootstrap))
        self.call_sites.add(key)
        return key

    def add_class(self, name, super_name, access, static_fields, instance_fields, methods,
                  interfaces=()):
        self.t(name)
        if super_name:
            self.t(super_name)
        for ty in interfaces:
            self.t(ty)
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
                elif op[0] == "invoke_range":
                    self.method(op[2])
                elif op[0] == "instance_of":
                    self.t(op[3])
                elif op[0] in ("sget", "sget_wide", "sget_object", "sput"):
                    self.field(op[2])
                elif op[0] in ("iget", "iput", "iget_object", "iput_object"):
                    self.field(op[3])
                elif op[0] in ("newinst", "newarray", "filled_range"):
                    self.t(op[1])
                elif op[0] == "sput_wide":
                    self.field(op[2])
                elif op[0] == "invoke_custom":
                    self.callsite(op[1])
                elif op[0] == "const_string":
                    self.s(op[2])
                elif op[0] == "sput_object":
                    self.field(op[2])
            for desc, _ in (asm.typed if asm else []):
                self.t(desc)
        self.classes.append({
            "name": name, "super": super_name, "access": access,
            "static_fields": static_fields, "instance_fields": instance_fields,
            "methods": methods, "interfaces": tuple(interfaces),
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
        # method_handles sorted by handle type, then by method id.
        self.handle_list = sorted(self.handles, key=lambda h: (h[0], self.midx[h[1]]))
        self.hidx = {h: i for i, h in enumerate(self.handle_list)}
        # call_site_ids sorted by bootstrap handle, name and method type.
        self.call_site_list = sorted(
            self.call_sites,
            key=lambda cs: (self.hidx[(4, cs[0])], self.sidx[cs[1]], self.pidx[self.proto(cs[2])]))
        self.csidx = {cs: i for i, cs in enumerate(self.call_site_list)}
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
                for entry in asm.tries:
                    typed = [(d, l) for d, l in asm.typed if asm.labels[l] == asm.labels[entry[2]]]
                    if len(entry) > 3:
                        typed = list(entry[3])
                    tries.append((asm.labels[entry[0]], asm.labels[entry[1]] - asm.labels[entry[0]],
                                  asm.labels[entry[2]], typed))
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
        self.call_site_off = self.class_off + 32 * nc
        self.handle_off = self.call_site_off + 4 * len(self.call_site_list)
        data_off = self.handle_off + 8 * len(self.handle_list)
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
                # Each try_item names its own encoded_catch_handler by a byte
                # offset into the list, and the list starts with its entry
                # count. One shared handler made every later try unwind to the
                # first try's catch code instead of its own.
                handlers = bytearray()
                offsets = []
                if tries:
                    handlers += uleb(len(tries))
                    for start, count, catch, typed in tries:
                        offsets.append(len(handlers))
                        handlers += sleb(-len(typed) if typed else 0)
                        for desc, label in typed:
                            handlers += uleb(self.tidx[desc]) + uleb(asm.labels[label])
                        handlers += uleb(catch)
                for i, (start, count, catch, typed) in enumerate(tries):
                    body += u32(start) + u16(count) + u16(offsets[i])
                body += handlers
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

        # interfaces, each a type_list the class_def points at. A class_def's
        # interfaces_off was always 0, so an APK class that implements an
        # interface could never satisfy a check-cast to it.
        self.iface_off = {}
        for c in self.classes:
            ifaces = c.get("interfaces") or ()
            if not ifaces:
                continue
            pad4()
            self.iface_off[c["name"]] = here()
            buf += u32(len(ifaces))
            for ty in ifaces:
                buf += u16(self.tidx[ty])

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

        # call_site_items' encoded_array: the bootstrap method handle, the
        # call site's name, its method type, then the static arguments (for
        # a concat call site the recipe and its constants, for a lambda call
        # site the SAM's type, the implementation handle, the instantiated
        # type).
        self.call_site_data = []
        for cs in self.call_site_list:
            self.call_site_data.append(here())
            vals = [bytes([(4 << 5) | 0x16]) + uleb(self.hidx[(4, cs[0])]),
                    enc_string(self.sidx[cs[1]]),
                    bytes([0x15]) + uleb(self.pidx[self.proto(cs[2])])]
            for c in cs[3:]:
                if c[0] == "str":
                    vals.append(enc_string(self.sidx[c[1]]))
                elif c[0] == "mtype":
                    vals.append(bytes([0x15]) + uleb(self.pidx[self.proto(c[1])]))
                elif c[0] == "mhandle":
                    vals.append(bytes([(c[1] << 5) | 0x16]) + uleb(self.hidx[(c[1], c[2])]))
                else:
                    vals.append(enc_int(c[1]))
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
        if self.call_site_list:
            entries.append((0x0007, len(self.call_site_list), self.call_site_off))
        if self.handle_list:
            entries.append((0x0008, len(self.handle_list), self.handle_off))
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
            out += u32(self.iface_off.get(c["name"], 0))  # interfaces_off
            out += u32(0xFFFFFFFF)  # source_file_idx
            out += u32(0)  # annotations_off
            out += u32(self.class_data_off[c["name"]])
            out += u32(self.static_values_off.get(c["name"], 0))
        for off in self.call_site_data:
            out += u32(off)
        for ty, method in self.handle_list:
            out += u16(ty) + u16(0) + u16(self.midx[method]) + u16(0)

        assert len(out) == data_off, (len(out), data_off)
        out += self.data

        # signature covers everything after the signature field; checksum
        # covers everything after the checksum field.
        sig = hashlib.sha1(bytes(out[32:])).digest()
        out[12:32] = sig
        chk = zlib.adler32(bytes(out[12:])) & 0xFFFFFFFF
        out[8:12] = u32(chk)
        self.dex = bytes(out)


def axml_manifest(activity="test.HelloActivity", plain_first=None):
    """A tiny real binary AndroidManifest: package test, one Activity.

    plain_first adds a second activity with no intent filter *before* the
    launcher: apkmeta.c must then pick the launcher from MAIN/LAUNCHER rather
    than from "the first activity", which is the only way to tell the two
    apart.

    apkmeta.c reads AXML directly (string pool, start/end element chunks).
    Attributes are matched by name here, so no resource-map chunk is needed.
    """
    pkg = "test"
    uri = "http://schemas.android.com/apk/res/android"
    strings = ["name", "package", "versionName", "activity", "application", "manifest",
               "android", uri, pkg, activity, "1.0",
               plain_first or "test.SplashActivity",
               # A launcher activity is the one whose intent filter carries MAIN
               # and LAUNCHER; apkmeta.c resolves it from this filter, so the
               # manifest has to carry one rather than relying on "first".
               "intent-filter", "action", "category",
               "android.intent.action.MAIN", "android.intent.category.LAUNCHER"]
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
              ] + ([start("activity", [(uri, "name", plain_first)]), end("activity")]
                   if plain_first else []) + [
              start("activity", [(uri, "name", activity)]),
              start("intent-filter", []),
              start("action", [(uri, "name", "android.intent.action.MAIN")]),
              end("action"),
              start("category", [(uri, "name", "android.intent.category.LAUNCHER")]),
              end("category"),
              end("intent-filter"),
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

    # The static method an invoke-static/range reaches: the last three of its
    # four registers are the parameters, so the body reads v1..v3.
    add3 = Asm(4, 3, 0)
    add3.add_int(1, 1, 2)
    add3.add_int(1, 1, 3)
    add3.return_(1)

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
    a.aput_int(4, 2, 3)
    a.const16(3, 1)
    a.const16(4, 20)
    a.aput_int(4, 2, 3)
    a.const4(3, 2)
    a.const16(4, 30)
    a.aput_int(4, 2, 3)
    a.const4(3, 3)
    a.const4(4, 5)
    a.aput_int(4, 2, 3)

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

    # An overlapping move-wide (v2, v1) must copy both halves before writing.
    # Joda's formatter shifts a long instant pair up by one register this way;
    # copying low then high made both words equal to the original low word.
    a.const_wide32(1, 0x80000000)
    a.move_wide(2, 1)
    a.invoke("virtual", (HELPER, "wide", "(J)J"), [6, 2, 3])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "overlapWide", "J"))

    # int-to-byte sign-extends: 255 becomes -1.
    a.const16(1, 255)
    a.int_to_byte(2, 1)
    a.sput(2, (HELLO, "signByte", "I"))

    conv = Asm(4, 0, 0)
    conv.const16(0, -5)
    conv.int_to_long(2, 0)
    conv.long_to_int(0, 2)
    conv.sput(0, (HELLO, "convNegLow", "I"))
    conv.long_to_int(0, 3)
    conv.sput(0, (HELLO, "convNegHigh", "I"))
    conv.const16(0, 1000)
    conv.int_to_long(2, 0)
    conv.long_to_int(0, 2)
    conv.sput(0, (HELLO, "convPos", "I"))
    conv.return_void()

    # int-to-long sign-extends a negative int into both wide cells, and
    # long-to-int reads the low half back: -5 becomes 0xFFFFFFFB/0xFFFFFFFF.
    a.const16(0, -5)
    a.int_to_long(2, 0)
    a.long_to_int(0, 2)
    a.sput(0, (HELLO, "convNegLow", "I"))
    a.long_to_int(0, 3)
    a.sput(0, (HELLO, "convNegHigh", "I"))
    a.const16(0, 1000)
    a.int_to_long(2, 0)
    a.long_to_int(0, 2)
    a.sput(0, (HELLO, "convPos", "I"))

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

    # fill-array-data with its payload at the END of the method, where dx puts
    # it: execution continues with the next instruction, not past the payload.
    # Adding the payload's length to the instruction's own end used to land in
    # the middle of a later instruction and read half an opcode (androidx's
    # R$styleable.<clinit> stopped the sudoku APK that way).
    a.const16(2, 4)
    a.newarray("[I", 3, 2)
    a.fill_array(3, [11, 22, 33, 44])
    a.const4(4, 3)
    a.aget(5, 3, 4)
    a.sput(5, (HELLO, "fillHit", "I"))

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
    a.invoke("virtual", (ACT, "getPackageManager", "()Landroid/content/pm/PackageManager;"), [8])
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
    a.const16(1, 10)
    a.sput(1, (HELLO, "switchHit", "I"))
    a.goto("swdone")
    a.label("sw1")
    a.const16(1, 11)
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

    # invoke-custom: test.Concat runs the concat call sites for real and the
    # altMetafactory one is refused as a catchable Java exception;
    # test.Lambdas then builds real function objects from metafactory call
    # sites and invokes them.
    a.invoke("static", (CONCAT, "run", "()V"), [])
    a.invoke("static", (LAMBDAS, "run", "()V"), [])
    a.invoke("static", (TEXTS, "run", "()V"), [])
    a.invoke("static", (MAPS, "run", "()V"), [])

    # java.lang.Math, java.util.Random, java.util.Date and Bundle/Intent
    # extras are real framework classes now: an app's own arithmetic, a
    # seeded random stream, the clock and typed extras all answer instead of
    # failing the next call.
    a.const16(0, -5)
    a.invoke("static", (MATH, "abs", "(I)I"), [0])
    a.move_result(1)
    a.sput(1, (HELLO, "mathAbs", "I"))
    a.sget(0, (INTEGER, "MIN_VALUE", "I"))
    a.invoke("static", (MATH, "abs", "(I)I"), [0])
    a.move_result(1)
    a.sput(1, (HELLO, "mathAbsMin", "I"))
    a.const4(0, 3)
    a.const4(1, 7)
    a.invoke("static", (MATH, "max", "(II)I"), [0, 1])
    a.move_result(1)
    a.sput(1, (HELLO, "mathMax", "I"))
    a.const4(0, 3)
    a.const4(1, 7)
    a.invoke("static", (MATH, "min", "(II)I"), [0, 1])
    a.move_result(1)
    a.sput(1, (HELLO, "mathMin", "I"))
    a.const16(0, -7)
    a.const4(1, 2)
    a.invoke("static", (MATH, "floorDiv", "(II)I"), [0, 1])
    a.move_result(1)
    a.sput(1, (HELLO, "mathFloorDiv", "I"))
    a.const16(0, -7)
    a.const4(1, 2)
    a.invoke("static", (MATH, "floorMod", "(II)I"), [0, 1])
    a.move_result(1)
    a.sput(1, (HELLO, "mathFloorMod", "I"))
    a.const_wide16(0, -5)
    a.invoke("static", (MATH, "abs", "(J)J"), [0, 1])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "mathAbsLong", "J"))
    a.const_wide16(0, 3)
    a.const_wide16(2, 7)
    a.invoke("static", (MATH, "max", "(JJ)J"), [0, 1, 2, 3])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathMaxLong", "J"))
    a.const16(0, 25)
    a.int_to_double(2, 0)
    a.const16(0, 10)
    a.int_to_double(4, 0)
    a.div_double(2, 4)
    a.invoke("static", (MATH, "abs", "(D)D"), [2, 3])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathAbsD", "D"))
    a.const16(0, 1)
    a.int_to_double(2, 0)
    a.const4(0, 2)
    a.int_to_double(4, 0)
    a.div_double(2, 4)
    a.neg_double(2)
    a.invoke("static", (MATH, "ceil", "(D)D"), [2, 3])
    a.move_result_wide(6)
    a.sput_wide(6, (HELLO, "mathCeil", "D"))
    a.invoke("static", (MATH, "floor", "(D)D"), [2, 3])
    a.move_result_wide(6)
    a.sput_wide(6, (HELLO, "mathFloor", "D"))
    # max/min of -0.0 and +0.0 is the sign Java pins down: max is +0.0,
    # min is -0.0, because they compare equal and the sign decides.
    a.const16(0, 0)
    a.int_to_double(2, 0)
    a.neg_double(2)
    a.const16(0, 0)
    a.int_to_double(4, 0)
    a.invoke("static", (MATH, "max", "(DD)D"), [2, 3, 4, 5])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathMaxZero", "D"))
    a.const16(0, 0)
    a.int_to_double(2, 0)
    a.neg_double(2)
    a.const16(0, 0)
    a.int_to_double(4, 0)
    a.invoke("static", (MATH, "min", "(DD)D"), [2, 3, 4, 5])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathMinZero", "D"))
    a.const16(0, 9)
    a.int_to_double(2, 0)
    a.invoke("static", (MATH, "sqrt", "(D)D"), [2, 3])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathSqrt", "D"))
    a.const16(0, 2)
    a.int_to_double(2, 0)
    a.const_wide16(4, 10)
    a.int_to_double(6, 4)
    a.invoke("static", (MATH, "pow", "(DD)D"), [2, 3, 6, 7])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathPow", "D"))
    a.const_wide16(0, 0)
    a.invoke("static", (MATH, "sin", "(D)D"), [0, 1])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "mathSin0", "D"))
    a.const_wide16(0, 0)
    a.invoke("static", (MATH, "cos", "(D)D"), [0, 1])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "mathCos0", "D"))
    a.const16(0, 1)
    a.int_to_double(2, 0)
    a.const16(0, 1)
    a.int_to_double(4, 0)
    a.invoke("static", (MATH, "atan2", "(DD)D"), [2, 3, 4, 5])
    a.move_result_wide(0)
    a.invoke("static", (MATH, "toDegrees", "(D)D"), [0, 1])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "mathToDeg", "D"))
    a.const16(0, 180)
    a.int_to_double(2, 0)
    a.invoke("static", (MATH, "toRadians", "(D)D"), [2, 3])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathToRad", "D"))
    a.const32(0, 0x40266666)  # 2.6f
    a.invoke("static", (MATH, "round", "(F)I"), [0])
    a.move_result(1)
    a.sput(1, (HELLO, "mathRoundF", "I"))
    a.const16(0, 5)
    a.int_to_double(2, 0)
    a.const4(0, 2)
    a.int_to_double(4, 0)
    a.div_double(2, 4)
    a.invoke("static", (MATH, "round", "(D)J"), [2, 3])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathRoundTie", "J"))
    a.const16(0, 5)
    a.int_to_double(2, 0)
    a.const4(0, 2)
    a.int_to_double(4, 0)
    a.div_double(2, 4)
    a.neg_double(2)
    a.invoke("static", (MATH, "round", "(D)J"), [2, 3])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "mathRoundNeg", "J"))
    a.sget_wide(0, (MATH, "PI", "D"))
    a.const16(2, 1000)
    a.int_to_double(4, 2)
    a.mul_double(0, 4)
    a.invoke("static", (MATH, "round", "(D)J"), [0, 1])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "mathPiRound", "J"))
    a.sget_wide(0, (MATH, "E", "D"))
    a.const16(2, 1000)
    a.int_to_double(4, 2)
    a.mul_double(0, 4)
    a.invoke("static", (MATH, "round", "(D)J"), [0, 1])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "mathERound", "J"))

    # java.util.Random is Java's own 48-bit LCG: a seeded stream is the
    # device's exact sequence, so a reseed agrees again and setSeed takes.
    a.newinst(RANDOM, 0)
    a.const_wide16(2, 42)
    a.invoke("direct", (RANDOM, "<init>", "(J)V"), [0, 2, 3])
    a.invoke("virtual", (RANDOM, "nextInt", "()I"), [0])
    a.move_result(2)
    a.sput(2, (HELLO, "randInt", "I"))
    a.const16(1, 100)
    a.invoke("virtual", (RANDOM, "nextInt", "(I)I"), [0, 1])
    a.move_result(3)
    a.sput(3, (HELLO, "randBound", "I"))
    a.invoke("virtual", (RANDOM, "nextLong", "()J"), [0])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "randLong", "J"))
    a.invoke("virtual", (RANDOM, "nextDouble", "()D"), [0])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "randDouble", "D"))
    a.invoke("virtual", (RANDOM, "nextFloat", "()F"), [0])
    a.move_result(2)
    a.const32(4, 0x447A0000)  # 1000f
    a.mul_float(2, 4)
    a.invoke("static", (MATH, "round", "(F)I"), [2])
    a.move_result(3)
    a.sput(3, (HELLO, "randFloat", "I"))
    a.invoke("virtual", (RANDOM, "nextBoolean", "()Z"), [0])
    a.move_result(2)
    a.sput(2, (HELLO, "randBool", "I"))
    a.newinst(RANDOM, 2)
    a.const_wide16(4, 42)
    a.invoke("direct", (RANDOM, "<init>", "(J)V"), [2, 4, 5])
    a.invoke("virtual", (RANDOM, "nextInt", "()I"), [2])
    a.move_result(4)
    a.sput(4, (HELLO, "randAgain", "I"))
    a.newinst(RANDOM, 2)
    a.invoke("direct", (RANDOM, "<init>", "()V"), [2])
    a.const_wide16(4, 7)
    a.invoke("virtual", (RANDOM, "setSeed", "(J)V"), [2, 4, 5])
    a.invoke("virtual", (RANDOM, "nextInt", "()I"), [2])
    a.move_result(4)
    a.sput(4, (HELLO, "randSeed", "I"))

    # java.util.Date: a millisecond instant, setTime and Java's toString.
    a.newinst(DATE, 0)
    a.invoke("direct", (DATE, "<init>", "()V"), [0])
    a.invoke("virtual", (DATE, "getTime", "()J"), [0])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "dateNow", "J"))
    a.invoke("virtual", (DATE, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "dateText", STR))
    a.newinst(DATE, 0)
    a.const_wide16(2, 0)
    a.invoke("direct", (DATE, "<init>", "(J)V"), [0, 2, 3])
    a.invoke("virtual", (DATE, "getTime", "()J"), [0])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "dateZero", "J"))
    a.const_wide16(2, 5000)
    a.invoke("virtual", (DATE, "setTime", "(J)V"), [0, 2, 3])
    a.invoke("virtual", (DATE, "getTime", "()J"), [0])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "dateSet", "J"))

    # android.os.Bundle: typed values in and back out, Java's defaults,
    # getString(name, default), and a Serializable that is not a String is a
    # catchable, logged-once refusal rather than a wrong value.
    a.newinst(BUNDLE, 0)
    a.invoke("direct", (BUNDLE, "<init>", "()V"), [0])
    a.const_string(1, "name")
    a.const_string(2, "Juka")
    a.invoke("virtual", (BUNDLE, "putString", "(Ljava/lang/String;Ljava/lang/String;)V"), [0, 1, 2])
    a.const_string(1, "count")
    a.const4(2, 7)
    a.invoke("virtual", (BUNDLE, "putInt", "(Ljava/lang/String;I)V"), [0, 1, 2])
    a.const_string(1, "big")
    a.const_wide16(2, 9)
    a.invoke("virtual", (BUNDLE, "putLong", "(Ljava/lang/String;J)V"), [0, 1, 2, 3])
    a.const_string(1, "on")
    a.const4(2, 1)
    a.invoke("virtual", (BUNDLE, "putBoolean", "(Ljava/lang/String;Z)V"), [0, 1, 2])
    a.const_string(1, "ratio")
    a.const32(2, 0x3FC00000)  # 1.5f
    a.invoke("virtual", (BUNDLE, "putFloat", "(Ljava/lang/String;F)V"), [0, 1, 2])
    a.const_string(1, "d")
    a.const16(4, 9)
    a.int_to_double(2, 4)
    a.invoke("static", (MATH, "sqrt", "(D)D"), [2, 3])
    a.move_result_wide(2)
    a.invoke("virtual", (BUNDLE, "putDouble", "(Ljava/lang/String;D)V"), [0, 1, 2, 3])
    a.const_string(1, "arr")
    a.const4(4, 2)
    a.newarray("[Ljava/lang/String;", 2, 4)
    a.const4(5, 0)
    a.const_string(3, "p")
    a.aput(3, 2, 5)
    a.const4(5, 1)
    a.const_string(3, "q")
    a.aput(3, 2, 5)
    a.const_string(1, "arr")
    a.invoke("virtual", (BUNDLE, "putStringArray", "(Ljava/lang/String;[Ljava/lang/String;)V"), [0, 1, 2])
    a.const_string(1, "count")
    a.invoke("virtual", (BUNDLE, "getInt", "(Ljava/lang/String;)I"), [0, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "bundleCount", "I"))
    a.const_string(1, "big")
    a.const_wide16(2, 0)
    a.invoke("virtual", (BUNDLE, "getLong", "(Ljava/lang/String;J)J"), [0, 1, 2, 3])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "bundleBig", "J"))
    a.const_string(1, "name")
    a.invoke("virtual", (BUNDLE, "getString", "(Ljava/lang/String;)Ljava/lang/String;"), [0, 1])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "bundleName", STR))
    a.const_string(1, "count")
    a.invoke("virtual", (BUNDLE, "containsKey", "(Ljava/lang/String;)Z"), [0, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "bundleKey", "I"))
    a.const_string(1, "nope")
    a.invoke("virtual", (BUNDLE, "containsKey", "(Ljava/lang/String;)Z"), [0, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "bundleNoKey", "I"))
    a.const_string(1, "missing")
    a.const16(2, 42)
    a.invoke("virtual", (BUNDLE, "getInt", "(Ljava/lang/String;I)I"), [0, 1, 2])
    a.move_result(3)
    a.sput(3, (HELLO, "bundleDefault", "I"))
    a.const_string(1, "nope")
    a.const_string(2, "dflt")
    a.invoke("virtual", (BUNDLE, "getString",
                         "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;"), [0, 1, 2])
    a.move_result_object(3)
    a.sput_object(3, (HELLO, "bundleStrDefault", STR))
    a.const_string(1, "big")
    a.const_wide16(2, 0)
    a.invoke("virtual", (BUNDLE, "getLong", "(Ljava/lang/String;J)J"), [0, 1, 2, 3])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "bundleLongDefault", "J"))
    a.const_string(1, "on")
    a.const4(2, 0)
    a.invoke("virtual", (BUNDLE, "getBoolean", "(Ljava/lang/String;Z)Z"), [0, 1, 2])
    a.move_result(3)
    a.sput(3, (HELLO, "bundleBool", "I"))
    a.const_string(1, "ratio")
    a.const32(2, 0)
    a.invoke("virtual", (BUNDLE, "getFloat", "(Ljava/lang/String;F)F"), [0, 1, 2])
    a.move_result(3)
    a.sput(3, (HELLO, "bundleFloat", "F"))
    a.const_string(1, "d")
    a.const_wide16(2, 0)
    a.invoke("virtual", (BUNDLE, "getDouble", "(Ljava/lang/String;D)D"), [0, 1, 2, 3])
    a.move_result_wide(2)
    a.sput_wide(2, (HELLO, "bundleDouble", "D"))
    a.const_string(1, "arr")
    a.invoke("virtual", (BUNDLE, "getStringArray", "(Ljava/lang/String;)[Ljava/lang/String;"), [0, 1])
    a.move_result_object(2)
    a.arraylength(3, 2)
    a.sput(3, (HELLO, "bundleArrLen", "I"))
    a.const4(5, 1)
    a.aget_object(3, 2, 5)
    a.sput_object(3, (HELLO, "bundleArr", STR))
    a.invoke("virtual", (BUNDLE, "size", "()I"), [0])
    a.move_result(2)
    a.sput(2, (HELLO, "bundleSize", "I"))
    a.const_string(1, "ser")
    a.const_string(2, "ok")
    a.invoke("virtual", (BUNDLE, "putSerializable",
                         "(Ljava/lang/String;Ljava/io/Serializable;)V"), [0, 1, 2])
    a.const_string(1, "ser")
    a.invoke("virtual", (BUNDLE, "getSerializable",
                         "(Ljava/lang/String;)Ljava/io/Serializable;"), [0, 1])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "bundleSerializable", STR))
    a.label("ser_start")
    a.newinst("java/util/ArrayList", 3)
    a.invoke("direct", ("Ljava/util/ArrayList;", "<init>", "()V"), [3])
    a.const_string(1, "list")
    a.invoke("virtual", (BUNDLE, "putSerializable",
                         "(Ljava/lang/String;Ljava/io/Serializable;)V"), [0, 1, 3])
    a.const4(2, 1)
    a.sput(2, (HELLO, "serializeOk", "I"))
    a.label("ser_end")
    a.goto("ser_done")
    a.label("ser_handler")
    a.const4(2, 1)
    a.sput(2, (HELLO, "serializeBlocked", "I"))
    a.label("ser_done")

    # android.content.Intent: the same typed extras; getExtras() hands out a
    # Bundle, and hasExtra/getIntExtra(name, default) answer.
    a.newinst(INTENT, 0)
    a.invoke("direct", (INTENT, "<init>", "()V"), [0])
    a.const_string(1, "count")
    a.const4(2, 7)
    a.invoke("virtual", (INTENT, "putExtra",
                         "(Ljava/lang/String;I)Landroid/content/Intent;"), [0, 1, 2])
    a.move_result_object(3)
    a.const_string(1, "name")
    a.const_string(2, "Juka")
    a.invoke("virtual", (INTENT, "putExtra",
                         "(Ljava/lang/String;Ljava/lang/String;)Landroid/content/Intent;"), [0, 1, 2])
    a.move_result_object(3)
    a.const_string(1, "count")
    a.const4(2, 0)
    a.invoke("virtual", (INTENT, "getIntExtra", "(Ljava/lang/String;I)I"), [0, 1, 2])
    a.move_result(2)
    a.sput(2, (HELLO, "intentCount", "I"))
    a.const_string(1, "name")
    a.invoke("virtual", (INTENT, "getStringExtra", "(Ljava/lang/String;)Ljava/lang/String;"), [0, 1])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "intentName", STR))
    a.const_string(1, "count")
    a.invoke("virtual", (INTENT, "hasExtra", "(Ljava/lang/String;)Z"), [0, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "intentHas", "I"))
    a.const_string(1, "nope")
    a.invoke("virtual", (INTENT, "hasExtra", "(Ljava/lang/String;)Z"), [0, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "intentNoHas", "I"))
    a.const_string(1, "missing")
    a.const16(2, 42)
    a.invoke("virtual", (INTENT, "getIntExtra", "(Ljava/lang/String;I)I"), [0, 1, 2])
    a.move_result(3)
    a.sput(3, (HELLO, "intentDefault", "I"))
    a.invoke("virtual", (INTENT, "getExtras", "()Landroid/os/Bundle;"), [0])
    a.move_result_object(3)
    a.const_string(1, "count")
    a.invoke("virtual", (BUNDLE, "getInt", "(Ljava/lang/String;)I"), [3, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "extrasCount", "I"))
    a.const_string(1, "name")
    a.invoke("virtual", (BUNDLE, "getString", "(Ljava/lang/String;)Ljava/lang/String;"), [3, 1])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "extrasName", STR))

    # ── java.lang.System: the clock, arraycopy in both array kinds, getenv ──
    a.invoke("static", (SYSTEM, "currentTimeMillis", "()J"), [])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "sysMillis", "J"))
    a.invoke("static", (SYSTEM, "nanoTime", "()J"), [])
    a.move_result_wide(0)
    a.sput_wide(0, (HELLO, "sysNanos", "J"))

    # int[]: {11,22,33} copied into dst[1..3]; dst[0] must stay 0.
    a.const4(0, 3)
    a.newarray("[I", 1, 0)
    a.const16(2, 11)
    a.const4(3, 0)
    a.aput_int(2, 1, 3)
    a.const16(2, 22)
    a.const4(3, 1)
    a.aput_int(2, 1, 3)
    a.const16(2, 33)
    a.const4(3, 2)
    a.aput_int(2, 1, 3)
    a.const4(0, 5)
    a.newarray("[I", 2, 0)
    a.const4(3, 0)  # srcPos
    a.const4(4, 1)  # destPos
    a.const4(5, 3)  # length
    a.invoke("static", (SYSTEM, "arraycopy",
                        "(Ljava/lang/Object;ILjava/lang/Object;II)V"), [1, 3, 2, 4, 5])
    a.const4(0, 0)
    a.aget(3, 2, 0)
    a.add_int(0, 0, 3)
    a.const4(3, 1)
    a.aget(4, 2, 3)
    a.add_int(0, 0, 4)
    a.const4(3, 2)
    a.aget(4, 2, 3)
    a.add_int(0, 0, 4)
    a.const4(3, 3)
    a.aget(4, 2, 3)
    a.add_int(0, 0, 4)
    a.sput(0, (HELLO, "sysCopy", "I"))  # 0+11+22+33

    # String[]: {"x","y"} copied into dst[0..1].
    a.const4(0, 2)
    a.newarray("[Ljava/lang/String;", 1, 0)
    a.const_string(2, "x")
    a.const4(3, 0)
    a.aput(2, 1, 3)
    a.const_string(2, "y")
    a.const4(3, 1)
    a.aput(2, 1, 3)
    a.const4(0, 2)
    a.newarray("[Ljava/lang/String;", 2, 0)
    a.const4(3, 0)
    a.const4(4, 0)
    a.const4(5, 2)
    a.invoke("static", (SYSTEM, "arraycopy",
                        "(Ljava/lang/Object;ILjava/lang/Object;II)V"), [1, 3, 2, 4, 5])
    a.const4(3, 1)
    a.aget_object(4, 2, 3)
    a.sput_object(4, (HELLO, "sysCopyText", STR))

    # getenv: the name the smoke runner exports, and the Map form.
    a.const_string(0, "ANDROIDRT_SMOKE_ENV")
    a.invoke("static", (SYSTEM, "getenv", "(Ljava/lang/String;)Ljava/lang/String;"), [0])
    a.move_result_object(1)
    a.sput_object(1, (HELLO, "sysEnv", STR))
    a.invoke("static", (SYSTEM, "getenv", "()Ljava/util/Map;"), [])
    a.move_result_object(2)
    a.const_string(3, "ANDROIDRT_SMOKE_ENV")
    a.invoke("virtual", (MAP, "containsKey", "(Ljava/lang/Object;)Z"), [2, 3])
    a.move_result(3)
    a.sput(3, (HELLO, "sysEnvAll", "I"))

    # The next tier of everyday startup code runs in its own frame, and so do
    # the refusals: each method has its own catch handler list (test/Trap.run
    # and run2 carry real DEX tries).
    a.invoke("static", (STARTUP, "run", "()V"), [])
    a.invoke("static", (TRAP, "run2", "()V"), [])
    a.invoke("static", (TRAP, "run", "()V"), [])
    a.sget(0, (TRAP, "copyBad", "I"))
    a.sput(0, (HELLO, "sysBad", "I"))
    a.sget(0, (TRAP, "copyOk", "I"))
    a.sput(0, (HELLO, "sysBadOk", "I"))
    a.sget(0, (TRAP, "fmtBlocked", "I"))
    a.sput(0, (HELLO, "fmtBlocked", "I"))
    a.sget(0, (TRAP, "fmtOk", "I"))
    a.sput(0, (HELLO, "fmtOk", "I"))

    # ── StringBuilder: a chained append, then insert/deleteCharAt/substring ──
    a.newinst(SB, 0)
    a.invoke("direct", (SB, "<init>", "()V"), [0])
    a.const_string(1, "v=")
    a.invoke("virtual", (SB, "append", "(Ljava/lang/String;)Ljava/lang/StringBuilder;"), [0, 1])
    a.move_result_object(0)
    a.const16(1, 42)
    a.invoke("virtual", (SB, "append", "(I)Ljava/lang/StringBuilder;"), [0, 1])
    a.move_result_object(0)
    a.const4(1, 1)
    a.invoke("virtual", (SB, "append", "(Z)Ljava/lang/StringBuilder;"), [0, 1])
    a.move_result_object(0)
    a.const16(1, 2)
    a.int_to_double(2, 1)
    a.invoke("virtual", (SB, "append", "(D)Ljava/lang/StringBuilder;"), [0, 2, 3])
    a.move_result_object(0)
    a.invoke("virtual", (SB, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(1)
    a.sput_object(1, (HELLO, "sbFmt", STR))

    a.newinst(SB, 0)
    a.invoke("direct", (SB, "<init>", "()V"), [0])
    a.const_string(1, "Hello")
    a.invoke("virtual", (SB, "append", "(Ljava/lang/String;)Ljava/lang/StringBuilder;"), [0, 1])
    a.move_result_object(0)
    a.const4(1, 5)
    a.const_string(2, "!")
    a.invoke("virtual", (SB, "insert", "(ILjava/lang/String;)Ljava/lang/StringBuilder;"), [0, 1, 2])
    a.move_result_object(0)
    a.const4(1, 5)
    a.invoke("virtual", (SB, "deleteCharAt", "(I)Ljava/lang/StringBuilder;"), [0, 1])
    a.move_result_object(0)
    a.const4(1, 4)
    a.const_string(2, "!")
    a.invoke("virtual", (SB, "insert", "(ILjava/lang/String;)Ljava/lang/StringBuilder;"), [0, 1, 2])
    a.move_result_object(0)
    a.const_string(1, "!")
    a.invoke("virtual", (SB, "indexOf", "(Ljava/lang/String;)I"), [0, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "sbInsIdx", "I"))
    a.const4(1, 2)
    a.const4(2, 5)
    a.invoke("virtual", (SB, "substring", "(II)Ljava/lang/String;"), [0, 1, 2])
    a.move_result_object(3)
    a.sput_object(3, (HELLO, "sbSub", STR))
    a.invoke("virtual", (SB, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(3)
    a.sput_object(3, (HELLO, "sbIns", STR))

    # StringBuffer is the same implementation behind its own return types.
    a.newinst(SBUF, 0)
    a.invoke("direct", (SBUF, "<init>", "()V"), [0])
    a.const_string(1, "buf")
    a.invoke("virtual", (SBUF, "append", "(Ljava/lang/String;)Ljava/lang/StringBuffer;"), [0, 1])
    a.move_result_object(0)
    a.const16(1, 7)
    a.invoke("virtual", (SBUF, "append", "(I)Ljava/lang/StringBuffer;"), [0, 1])
    a.move_result_object(0)
    a.invoke("virtual", (SBUF, "reverse", "()Ljava/lang/StringBuffer;"), [0])
    a.move_result_object(0)
    a.invoke("virtual", (SBUF, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(1)
    a.sput_object(1, (HELLO, "sbBuf", STR))

    # ── String.format: %s %d %b %c, then width/pad/hex/precision/grouping ──
    a.const4(0, 4)
    a.newarray("[Ljava/lang/Object;", 1, 0)
    a.const4(2, 0)
    a.const_string(3, "s")
    a.aput(3, 1, 2)
    a.const4(2, 1)
    a.const16(3, 42)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [3])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.const4(2, 2)
    a.const4(3, 1)
    a.invoke("static", (BOOLBOX, "valueOf", "(Z)Ljava/lang/Boolean;"), [3])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.const4(2, 3)
    a.const16(3, 65)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [3])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.const_string(2, "%s-%d-%b-%c")
    a.invoke("static", (STR, "format",
                        "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;"), [2, 1])
    a.move_result_object(3)
    a.sput_object(3, (HELLO, "fmt1", STR))

    a.const4(0, 5)
    a.newarray("[Ljava/lang/Object;", 1, 0)
    a.const4(2, 0)
    a.const16(3, 42)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [3])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.const4(2, 1)
    a.const_string(3, "ab")
    a.aput(3, 1, 2)
    a.const4(2, 2)
    a.const16(3, 255)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [3])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.const4(2, 3)
    a.const16(3, 5)
    a.int_to_double(4, 3)
    a.const4(3, 2)
    a.int_to_double(6, 3)
    a.div_double(4, 6)
    a.invoke("static", (DBLBOX, "valueOf", "(D)Ljava/lang/Double;"), [4, 5])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.const4(2, 4)
    a.const32(3, 1234567)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [3])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.const_string(2, "%05d|%-4s|%x|%.2f|%,d|%%")
    a.invoke("static", (STR, "format",
                        "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;"), [2, 1])
    a.move_result_object(3)
    a.sput_object(3, (HELLO, "fmt2", STR))

    # The Locale-taking form formats the same way for the default locale.
    a.const4(0, 1)
    a.newarray("[Ljava/lang/Object;", 1, 0)
    a.const4(2, 0)
    a.const16(3, 7)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [3])
    a.move_result_object(3)
    a.aput(3, 1, 2)
    a.invoke("static", (LOCALE, "getDefault", "()Ljava/util/Locale;"), [])
    a.move_result_object(2)
    a.const_string(3, "%d!")
    a.invoke("static", (STR, "format",
                        "(Ljava/util/Locale;Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;"),
             [2, 3, 1])
    a.move_result_object(4)
    a.sput_object(4, (HELLO, "fmt3", STR))


    # ── ArrayList: add(index, e), toString, indexOf, iterator remove ──
    a.newinst(LIST, 0)
    a.invoke("direct", (LIST, "<init>", "()V"), [0])
    a.const_string(1, "a")
    a.invoke("virtual", (LIST, "add", "(Ljava/lang/Object;)Z"), [0, 1])
    a.const_string(1, "c")
    a.invoke("virtual", (LIST, "add", "(Ljava/lang/Object;)Z"), [0, 1])
    a.const4(1, 1)
    a.const_string(2, "b")
    a.invoke("virtual", (LIST, "add", "(ILjava/lang/Object;)V"), [0, 1, 2])
    a.invoke("virtual", (LIST, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(1)
    a.sput_object(1, (HELLO, "listStr", STR))
    a.const_string(1, "b")
    a.invoke("virtual", (LIST, "indexOf", "(Ljava/lang/Object;)I"), [0, 1])
    a.move_result(2)
    a.sput(2, (HELLO, "listIdx", "I"))
    a.invoke("virtual", (LIST, "iterator", "()Ljava/util/Iterator;"), [0])
    a.move_result_object(1)
    a.invoke("interface", (ITER, "next", "()Ljava/lang/Object;"), [1])
    a.move_result_object(2)
    a.invoke("interface", (ITER, "next", "()Ljava/lang/Object;"), [1])
    a.move_result_object(2)
    a.invoke("interface", (ITER, "remove", "()V"), [1])
    a.invoke("virtual", (LIST, "size", "()I"), [0])
    a.move_result(2)
    a.sput(2, (HELLO, "listIterSize", "I"))
    a.const_string(2, "b")
    a.invoke("virtual", (LIST, "contains", "(Ljava/lang/Object;)Z"), [0, 2])
    a.move_result(2)
    a.sput(2, (HELLO, "listIterGone", "I"))
    a.invoke("virtual", (LIST, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "listAfter", STR))

    # ── the Collection methods an app calls on its own list and set ──
    a.const_string(1, "keep")
    a.const_string(2, "drop")
    a.newinst(LIST, 3)
    a.invoke("direct", (LIST, "<init>", "()V"), [3])
    a.invoke("virtual", (LIST, "add", "(Ljava/lang/Object;)Z"), [3, 1])
    a.invoke("virtual", (LIST, "add", "(Ljava/lang/Object;)Z"), [3, 2])
    a.newinst(LIST, 0)
    a.invoke("direct", (LIST, "<init>", "(Ljava/util/Collection;)V"), [0, 3])
    a.invoke("virtual", (LIST, "addAll", "(Ljava/util/Collection;)Z"), [0, 3])
    a.invoke("virtual", (LIST, "size", "()I"), [0])
    a.move_result(1)
    a.sput(1, (HELLO, "listAllSize", "I"))
    a.const_string(1, "keep")
    a.invoke("virtual", (LIST, "lastIndexOf", "(Ljava/lang/Object;)I"), [0, 1])
    a.move_result(1)
    a.sput(1, (HELLO, "listLast", "I"))
    a.invoke("virtual", (LIST, "toArray", "()[Ljava/lang/Object;"), [0])
    a.move_result_object(1)
    a.arraylength(2, 1)
    a.sput(2, (HELLO, "listArrLen", "I"))
    a.newinst(LIST, 1)
    a.invoke("direct", (LIST, "<init>", "()V"), [1])
    a.const_string(2, "keep")
    a.invoke("virtual", (LIST, "add", "(Ljava/lang/Object;)Z"), [1, 2])
    a.invoke("virtual", (LIST, "retainAll", "(Ljava/util/Collection;)Z"), [0, 1])
    a.invoke("virtual", (LIST, "size", "()I"), [0])
    a.move_result(2)
    a.sput(2, (HELLO, "listRetainSize", "I"))
    # HashSet answers the same methods, and addAll still de-duplicates.
    a.newinst("Ljava/util/HashSet;", 3)
    a.invoke("direct", ("Ljava/util/HashSet;", "<init>", "()V"), [3])
    a.invoke("virtual", ("Ljava/util/HashSet;", "addAll", "(Ljava/util/Collection;)Z"), [3, 1])
    a.invoke("virtual", ("Ljava/util/HashSet;", "size", "()I"), [3])
    a.move_result(4)
    a.sput(4, (HELLO, "setAllSize", "I"))
    a.invoke("virtual", ("Ljava/util/HashSet;", "containsAll", "(Ljava/util/Collection;)Z"), [3, 1])
    a.move_result(4)
    a.sput(4, (HELLO, "setAllHas", "I"))
    a.invoke("virtual", ("Ljava/util/HashSet;", "toArray", "()[Ljava/lang/Object;"), [3])
    a.move_result_object(4)
    a.arraylength(5, 4)
    a.sput(5, (HELLO, "setArrLen", "I"))
    # HashMap: a default for a missing key, the old value kept by putIfAbsent,
    # and putAll copying every entry.
    a.newinst(HMAP, 0)
    a.invoke("direct", (HMAP, "<init>", "()V"), [0])
    a.const_string(1, "k")
    a.const4(2, 3)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [2])
    a.move_result_object(3)
    a.invoke("virtual", (HMAP, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"), [0, 1, 3])
    a.const_string(1, "missing")
    a.const_string(2, "dflt")
    a.invoke("virtual", (HMAP, "getOrDefault",
                        "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"), [0, 1, 2])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "mapDefault", STR))
    a.const_string(1, "k")
    a.const4(2, 6)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [2])
    a.move_result_object(3)
    a.invoke("virtual", (HMAP, "putIfAbsent",
                        "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"), [0, 1, 3])
    a.invoke("virtual", (HMAP, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "mapAbsent", STR))
    a.newinst(HMAP, 1)
    a.invoke("direct", (HMAP, "<init>", "()V"), [1])
    a.const_string(2, "z")
    a.const4(4, 5)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [4])
    a.move_result_object(5)
    a.invoke("virtual", (HMAP, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"), [1, 2, 5])
    a.invoke("virtual", (HMAP, "putAll", "(Ljava/util/Map;)V"), [0, 1])
    a.invoke("virtual", (HMAP, "size", "()I"), [0])
    a.move_result(1)
    a.sput(1, (HELLO, "mapPutAll", "I"))

    # ── HashMap: toString and the views' Java shapes, iterator remove ──
    a.newinst(HMAP, 0)
    a.invoke("direct", (HMAP, "<init>", "()V"), [0])
    a.const_string(1, "k1")
    a.const16(2, 1)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [2])
    a.move_result_object(3)
    a.invoke("virtual", (HMAP, "put",
                        "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"), [0, 1, 3])
    a.move_result_object(3)
    a.invoke("virtual", (HMAP, "toString", "()Ljava/lang/String;"), [0])
    a.move_result_object(1)
    a.sput_object(1, (HELLO, "mapStr", STR))
    a.invoke("virtual", (HMAP, "keySet", "()Ljava/util/Set;"), [0])
    a.move_result_object(1)
    a.invoke("virtual", (SET, "toString", "()Ljava/lang/String;"), [1])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "mapKeyList", STR))
    a.invoke("virtual", (HMAP, "values", "()Ljava/util/Collection;"), [0])
    a.move_result_object(1)
    a.invoke("virtual", (COLL, "toString", "()Ljava/lang/String;"), [1])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "mapValues", STR))
    a.invoke("virtual", (HMAP, "entrySet", "()Ljava/util/Set;"), [0])
    a.move_result_object(1)
    a.invoke("virtual", (SET, "toString", "()Ljava/lang/String;"), [1])
    a.move_result_object(2)
    a.sput_object(2, (HELLO, "mapEntryList", STR))
    a.invoke("virtual", (HMAP, "keySet", "()Ljava/util/Set;"), [0])
    a.move_result_object(1)
    a.invoke("virtual", (SET, "iterator", "()Ljava/util/Iterator;"), [1])
    a.move_result_object(2)
    a.invoke("interface", (ITER, "next", "()Ljava/lang/Object;"), [2])
    a.move_result_object(3)
    a.invoke("interface", (ITER, "remove", "()V"), [2])
    a.invoke("virtual", (HMAP, "size", "()I"), [0])
    a.move_result(3)
    a.sput(3, (HELLO, "mapIterSize", "I"))
    a.const_string(3, "k1")
    a.invoke("virtual", (HMAP, "containsKey", "(Ljava/lang/Object;)Z"), [0, 3])
    a.move_result(3)
    a.sput(3, (HELLO, "mapIterGone", "I"))

    # ── boxed equality, hashing and Java's own text ──
    a.const16(0, 1000)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [0])
    a.move_result_object(1)
    a.const16(0, 1000)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [0])
    a.move_result_object(2)
    a.invoke("virtual", (INTBOX, "equals", "(Ljava/lang/Object;)Z"), [1, 2])
    a.move_result(3)
    a.sput(3, (HELLO, "boxEq", "I"))
    a.invoke("virtual", (INTBOX, "hashCode", "()I"), [2])
    a.move_result(3)
    a.sput(3, (HELLO, "boxHash", "I"))
    a.const4(0, 7)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [0])
    a.move_result_object(1)
    a.const_wide16(2, 7)
    a.invoke("static", (LONGBOX, "valueOf", "(J)Ljava/lang/Long;"), [2, 3])
    a.move_result_object(4)
    a.invoke("virtual", (INTBOX, "equals", "(Ljava/lang/Object;)Z"), [1, 4])
    a.move_result(5)
    a.sput(5, (HELLO, "boxEqCross", "I"))
    a.const16(0, 3)
    a.int_to_double(2, 0)
    a.invoke("static", (DBLBOX, "valueOf", "(D)Ljava/lang/Double;"), [2, 3])
    a.move_result_object(4)
    a.invoke("virtual", (DBLBOX, "toString", "()Ljava/lang/String;"), [4])
    a.move_result_object(4)
    a.sput_object(4, (HELLO, "dblText", STR))
    a.const32(0, 0x3FC00000)  # 1.5f
    a.invoke("static", (FLTBOX, "valueOf", "(F)Ljava/lang/Float;"), [0])
    a.move_result_object(1)
    a.invoke("virtual", (FLTBOX, "toString", "()Ljava/lang/String;"), [1])
    a.move_result_object(1)
    a.sput_object(1, (HELLO, "fltText", STR))

    # invoke-*/range: the method index and the first register were read out
    # of order, so every /range call in an obfuscated APK threw VerifyError.
    # Three words from v2, v3 and v4 reach a static method that sums them;
    # a swapped decode would read 100 as the method index and v2's two as the
    # first register instead.
    a.const16(2, 100)
    a.const16(3, 20)
    a.const4(4, 3)
    a.invoke_range("static", (HELLO, "add3", "(III)I"), 2, 3)
    a.move_result(5)
    a.sput(5, (HELLO, "range", "I"))

    # A check-cast follows the interfaces a class_def lists: an Impl is a
    # Greeter but not an Other, and the framework's own Activity is a
    # LifecycleOwner through a superclass's list.
    a.newinst(IMPL, 6)
    a.invoke("direct", (IMPL, "<init>", "()V"), [6])
    a.check_cast(6, GREETER)
    a.instance_of(7, 6, GREETER)
    a.sput(7, (HELLO, "iface", "I"))
    a.instance_of(7, 6, OTHER)
    a.sput(7, (HELLO, "notIface", "I"))

    # java.util.ArrayList: a real size, a real element, and a get() past the
    # end throws a catchable IndexOutOfBoundsException that names the index
    # and the length, as Java's own message does.
    a.newinst(ALIST, 6)
    a.invoke("direct", (ALIST, "<init>", "()V"), [6])
    a.const16(0, 1001)
    a.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [0])
    a.move_result_object(0)
    a.invoke("virtual", (ALIST, "add", "(Ljava/lang/Object;)Z"), [6, 0])
    a.invoke("virtual", (ALIST, "size", "()I"), [6])
    a.move_result(7)
    a.sput(7, (HELLO, "listSize", "I"))
    a.const4(0, 0)
    a.invoke("virtual", (ALIST, "get", "(I)Ljava/lang/Object;"), [6, 0])
    a.move_result_object(0)
    a.invoke("virtual", (INTBOX, "intValue", "()I"), [0])
    a.move_result(7)
    a.sput(7, (HELLO, "listFirst", "I"))
    a.label("list_start")
    a.const4(0, 3)
    a.invoke("virtual", (ALIST, "get", "(I)Ljava/lang/Object;"), [6, 0])
    a.label("list_end")
    a.goto("list_done")
    a.label("list_catch")
    a.const4(7, 1)
    a.sput(7, (HELLO, "listMiss", "I"))
    a.label("list_done")
    # add-int/lit8 (22b): the case is unit1's high byte and the source
    # register its low byte, so 5+3 is 8 and 9+(-2) is 7.
    a.const4(0, 5)
    a.raw([0xD8 | (0 << 8), (3 << 8) | 0])
    a.sput(0, (HELLO, "lit8Add", "I"))
    a.const16(1, 9)  # 9 is too wide for the four bits const/4 has
    a.raw([0xD8 | (1 << 8), (0xFE << 8) | 1])
    a.sput(1, (HELLO, "lit8Sub", "I"))

    a.label("finish")
    a.invoke("virtual", (ACT, "finish", "()V"), [8])
    a.return_void()
    a.tries.append(("try_start", "try_end", "catch"))
    # The null throw picks the typed NullPointerException handler that sits
    # in front of this try's catch-all; the catch-all alone would also catch
    # it, which is what the same encoded handler must not do.
    a.tries.append(("try2_start", "try2_end", "catch", [("Ljava/lang/NullPointerException;", "typed")]))
    a.tries.append(("bad35_start", "bad35_end", "count_handler"))
    a.tries.append(("badarr_start", "badarr_end", "array_handler"))
    a.tries.append(("badop_start", "badop_end", "opcode_handler"))
    a.tries.append(("clinit1_start", "clinit1_end", "clinit_handler"))
    a.tries.append(("clinit2_start", "clinit2_end", "clinit2_handler"))
    # The try items must be in ascending start order, so this one is
    # appended after the earlier ranges, not where its code sits.
    a.tries.append(("list_start", "list_end", "list_catch"))
    a.typed.append(("Ljava/lang/NullPointerException;", "typed"))
    a.typed.append(("Ljava/lang/VerifyError;", "count_handler"))
    a.typed.append(("Ljava/lang/IllegalArgumentException;", "array_handler"))
    a.typed.append(("Ljava/lang/UnsupportedOperationException;", "opcode_handler"))
    a.typed.append(("Ljava/lang/NoClassDefFoundError;", "clinit2_handler"))
    a.typed.append(("Ltest/BoomError;", "clinit_handler"))
    a.tries.append(("ser_start", "ser_end", "ser_handler"))
    a.typed.append(("Ljava/lang/ClassCastException;", "ser_handler"))

    # test/Trap.run(): the two refusals that must be catchable Java
    # exceptions live in their own DEX method, so each of their tries has this
    # frame's own encoded catch handler list.
    trap = Asm(5, 0, 4)
    trap.label("sysbad_start")
    trap.const4(0, 1)
    trap.newarray("[I", 1, 0)
    trap.const4(0, 1)
    trap.newarray("[Ljava/lang/String;", 2, 0)
    trap.const4(3, 0)
    trap.const4(4, 1)
    trap.invoke("static", (SYSTEM, "arraycopy",
                           "(Ljava/lang/Object;ILjava/lang/Object;II)V"), [1, 3, 2, 3, 4])
    trap.const4(0, 1)
    trap.sput(0, (TRAP, "copyOk", "I"))
    trap.label("sysbad_end")
    trap.goto("sysbad_done")
    trap.label("sysbad_handler")
    trap.const4(0, 1)
    trap.sput(0, (TRAP, "copyBad", "I"))
    trap.label("sysbad_done")

    trap.label("fmtbad_start")
    trap.const4(0, 1)
    trap.newarray("[Ljava/lang/Object;", 1, 0)
    trap.const4(2, 0)
    trap.const16(3, 7)
    trap.invoke("static", (INTBOX, "valueOf", "(I)Ljava/lang/Integer;"), [3])
    trap.move_result_object(3)
    trap.aput(3, 1, 2)
    trap.const_string(2, "%e")
    trap.invoke("static", (STR, "format",
                           "(Ljava/lang/String;[Ljava/lang/Object;)Ljava/lang/String;"), [2, 1])
    trap.move_result_object(3)
    trap.const4(0, 1)
    trap.sput(0, (TRAP, "fmtOk", "I"))
    trap.label("fmtbad_end")
    trap.goto("fmtbad_done")
    trap.label("fmtbad_handler")
    trap.const4(0, 1)
    trap.sput(0, (TRAP, "fmtBlocked", "I"))
    trap.label("fmtbad_done")
    trap.return_void()
    trap.tries.append(("sysbad_start", "sysbad_end", "sysbad_handler"))
    trap.typed.append(("Ljava/lang/ArrayStoreException;", "sysbad_handler"))
    trap.tries.append(("fmtbad_start", "fmtbad_end", "fmtbad_handler"))
    trap.typed.append(("Ljava/util/UnknownFormatConversionException;", "fmtbad_handler"))

    # Startup code's own exceptions: a NumberFormatException from
    # Integer.parseInt("nope"), an ArrayIndexOutOfBoundsException from a bad
    # element read, and a NullPointerException from a null receiver. Each has
    # its own try and its typed handler in this frame's own handler list.
    trap2 = Asm(4, 0, 2)
    trap2.label("nfe_start")
    trap2.const_string(0, "nope")
    trap2.invoke("static", (INTEGER, "parseInt", "(Ljava/lang/String;)I"), [0])
    trap2.move_result(0)
    trap2.const4(1, 1)
    trap2.sput(1, (TRAP, "nfeOk", "I"))
    trap2.label("nfe_end")
    trap2.goto("nfe_done")
    trap2.label("nfe_handler")
    trap2.const4(1, 1)
    trap2.sput(1, (TRAP, "nfeCaught", "I"))
    trap2.label("nfe_done")

    trap2.label("aio_start")
    trap2.const4(0, 1)
    trap2.newarray("[I", 1, 0)
    trap2.const4(2, 2)
    trap2.aget(3, 1, 2)
    trap2.const4(1, 1)
    trap2.sput(1, (TRAP, "aioOk", "I"))
    trap2.label("aio_end")
    trap2.goto("aio_done")
    trap2.label("aio_handler")
    trap2.const4(1, 1)
    trap2.sput(1, (TRAP, "aioCaught", "I"))
    trap2.label("aio_done")

    trap2.label("nul_start")
    trap2.const4(0, 0)
    trap2.invoke("virtual", (STR, "length", "()I"), [0])
    trap2.move_result(1)
    trap2.const4(1, 1)
    trap2.sput(1, (TRAP, "nulOk", "I"))
    trap2.label("nul_end")
    trap2.goto("nul_done")
    trap2.label("nul_handler")
    trap2.const4(1, 1)
    trap2.sput(1, (TRAP, "nulCaught", "I"))
    trap2.label("nul_done")
    trap2.return_void()
    trap2.tries.append(("nfe_start", "nfe_end", "nfe_handler"))
    trap2.typed.append(("Ljava/lang/NumberFormatException;", "nfe_handler"))
    trap2.tries.append(("aio_start", "aio_end", "aio_handler"))
    trap2.typed.append(("Ljava/lang/ArrayIndexOutOfBoundsException;", "aio_handler"))
    trap2.tries.append(("nul_start", "nul_end", "nul_handler"))
    trap2.typed.append(("Ljava/lang/NullPointerException;", "nul_handler"))

    # ── test/Startup.run(): the everyday Java startup calls ────────────────
    # Boxed parse/format, String's utilities, java.util.Arrays over real
    # arrays, Character's ASCII answers, System's properties and the two
    # PrintStreams. The results land in test/HelloActivity's static fields,
    # where the C test reads them back through the Java environment.
    st = Asm(10, 0, 3)

    # Integer.parseInt / Radix / toHexString / toBinaryString / toOctalString
    st.const_string(0, "42")
    st.invoke("static", (INTEGER, "parseInt", "(Ljava/lang/String;)I"), [0])
    st.move_result(0)
    st.sput(0, (HELLO, "jParse", "I"))
    st.const_string(0, "1f")
    st.const16(1, 16)
    st.invoke("static", (INTEGER, "parseInt", "(Ljava/lang/String;I)I"), [0, 1])
    st.move_result(0)
    st.sput(0, (HELLO, "jRadix", "I"))
    st.const16(0, 255)
    st.invoke("static", (INTEGER, "toHexString", "(I)Ljava/lang/String;"), [0])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jHex", STR))
    st.const16(0, 10)
    st.invoke("static", (INTEGER, "toBinaryString", "(I)Ljava/lang/String;"), [0])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jBin", STR))
    st.const16(0, 8)
    st.invoke("static", (INTEGER, "toOctalString", "(I)Ljava/lang/String;"), [0])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jOct", STR))

    # Long.parseLong and Long.toHexString
    st.const_string(0, "9000000000")
    st.invoke("static", (LONGBOX, "parseLong", "(Ljava/lang/String;)J"), [0])
    st.move_result_wide(0)
    st.sput_wide(0, (HELLO, "jLong", "J"))
    st.const_wide16(0, 255)
    st.invoke("static", (LONGBOX, "toHexString", "(J)Ljava/lang/String;"), [0, 1])
    st.move_result_object(2)
    st.sput_object(2, (HELLO, "jLongHex", STR))

    # Double.parseDouble trims; Double.toString writes the value back
    st.const_string(0, " 2.5 ")
    st.invoke("static", (DBLBOX, "parseDouble", "(Ljava/lang/String;)D"), [0])
    st.move_result_wide(0)
    st.invoke("static", (DBLBOX, "toString", "(D)Ljava/lang/String;"), [0, 1])
    st.move_result_object(2)
    st.sput_object(2, (HELLO, "jDblText", STR))

    # Float.toString of a float constant (1.5f = 0x3fc00000)
    st.const32(0, 0x3FC00000)
    st.invoke("static", (FLTBOX, "toString", "(F)Ljava/lang/String;"), [0])
    st.move_result_object(2)
    st.sput_object(2, (HELLO, "jFltText", STR))

    # Boolean.parseBoolean
    st.const_string(0, "TRUE")
    st.invoke("static", (BOOLBOX, "parseBoolean", "(Ljava/lang/String;)Z"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jBoolParse", "I"))

    # String.trim / case / compareToIgnoreCase / equalsIgnoreCase / repeat
    st.const_string(0, "  hi  ")
    st.invoke("virtual", (STR, "trim", "()Ljava/lang/String;"), [0])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jTrim", STR))
    st.const_string(0, "abc")
    st.invoke("virtual", (STR, "toUpperCase", "()Ljava/lang/String;"), [0])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jUpper", STR))
    st.const_string(0, "ABC")
    st.const_string(1, "abc")
    st.invoke("virtual", (STR, "compareToIgnoreCase", "(Ljava/lang/String;)I"), [0, 1])
    st.move_result(2)
    st.sput(2, (HELLO, "jCmpIC", "I"))
    st.const_string(0, "AbC")
    st.const_string(1, "aBc")
    st.invoke("virtual", (STR, "equalsIgnoreCase", "(Ljava/lang/String;)Z"), [0, 1])
    st.move_result(2)
    st.sput(2, (HELLO, "jEqIC", "I"))
    st.const_string(0, "ab")
    st.const4(1, 3)
    st.invoke("virtual", (STR, "repeat", "(I)Ljava/lang/String;"), [0, 1])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jRepeat", STR))

    # indexOf(int), indexOf(int,int), lastIndexOf(int), startsWith(String,int)
    st.const_string(0, "banana")
    st.const16(1, 110)
    st.invoke("virtual", (STR, "indexOf", "(I)I"), [0, 1])
    st.move_result(1)
    st.sput(1, (HELLO, "jIdx", "I"))
    st.const_string(0, "banana")
    st.const16(1, 110)
    st.const4(2, 3)
    st.invoke("virtual", (STR, "indexOf", "(II)I"), [0, 1, 2])
    st.move_result(1)
    st.sput(1, (HELLO, "jIdxFrom", "I"))
    st.const_string(0, "banana")
    st.const16(1, 97)
    st.invoke("virtual", (STR, "lastIndexOf", "(I)I"), [0, 1])
    st.move_result(1)
    st.sput(1, (HELLO, "jLastIdx", "I"))
    st.const_string(0, "hello")
    st.const_string(1, "llo")
    st.const4(2, 2)
    st.invoke("virtual", (STR, "startsWith", "(Ljava/lang/String;I)Z"), [0, 1, 2])
    st.move_result(3)
    st.sput(3, (HELLO, "jStartsAt", "I"))

    # split: "a,b,c".split(",") and the two-argument limit form
    st.const_string(0, "a,b,c")
    st.const_string(1, ",")
    st.invoke("virtual", (STR, "split", "(Ljava/lang/String;)[Ljava/lang/String;"), [0, 1])
    st.move_result_object(0)
    st.arraylength(1, 0)
    st.sput(1, (HELLO, "jSplitCount", "I"))
    st.const4(1, 0)
    st.aget_object(2, 0, 1)
    st.sput_object(2, (HELLO, "jSplitFirst", STR))
    st.const_string(0, "a,b,c")
    st.const_string(1, ",")
    st.const4(2, 2)
    st.invoke("virtual", (STR, "split", "(Ljava/lang/String;I)[Ljava/lang/String;"), [0, 1, 2])
    st.move_result_object(0)
    st.arraylength(1, 0)
    st.sput(1, (HELLO, "jSplitLimit", "I"))

    # int[] a = {3,1,2}; Arrays.sort(a)
    st.const4(0, 3)
    st.newarray("[I", 1, 0)
    st.const4(2, 0)
    st.const4(3, 3)
    st.aput_int(3, 1, 2)
    st.const4(2, 1)
    st.const4(3, 1)
    st.aput_int(3, 1, 2)
    st.const4(2, 2)
    st.const4(3, 2)
    st.aput_int(3, 1, 2)
    st.invoke("static", (ARRAYS, "sort", "([I)V"), [1])
    st.const4(2, 0)
    st.aget(3, 1, 2)
    st.sput(3, (HELLO, "jSortFirst", "I"))
    st.const4(2, 2)
    st.aget(3, 1, 2)
    st.sput(3, (HELLO, "jSortLast", "I"))

    # int[] b = new int[3]; Arrays.fill(b, 7)
    st.const4(0, 3)
    st.newarray("[I", 4, 0)
    st.const4(5, 7)
    st.invoke("static", (ARRAYS, "fill", "([II)V"), [4, 5])
    st.const4(2, 1)
    st.aget(3, 4, 2)
    st.sput(3, (HELLO, "jFill", "I"))

    # Arrays.toString(a).trim().toUpperCase().replace(',', ';')
    st.invoke("static", (ARRAYS, "toString", "([I)Ljava/lang/String;"), [1])
    st.move_result_object(0)
    st.invoke("virtual", (STR, "trim", "()Ljava/lang/String;"), [0])
    st.move_result_object(0)
    st.invoke("virtual", (STR, "toUpperCase", "()Ljava/lang/String;"), [0])
    st.move_result_object(0)
    st.const16(2, 44)
    st.const16(3, 59)
    st.invoke("virtual", (STR, "replace", "(CC)Ljava/lang/String;"), [0, 2, 3])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jJoin", STR))

    # Arrays.copyOf / copyOfRange / equals
    st.const4(2, 5)
    st.invoke("static", (ARRAYS, "copyOf", "([II)[I"), [1, 2])
    st.move_result_object(4)
    st.arraylength(3, 4)
    st.sput(3, (HELLO, "jCopyLen", "I"))
    st.const4(2, 2)
    st.invoke("static", (ARRAYS, "copyOf", "([II)[I"), [1, 2])
    st.move_result_object(4)
    st.const4(3, 1)
    st.aget(5, 4, 3)
    st.sput(5, (HELLO, "jCopyVal", "I"))
    st.const4(2, 1)
    st.const4(3, 3)
    st.invoke("static", (ARRAYS, "copyOfRange", "([III)[I"), [1, 2, 3])
    st.move_result_object(4)
    st.invoke("static", (ARRAYS, "toString", "([I)Ljava/lang/String;"), [4])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jRangeText", STR))
    st.const4(0, 3)
    st.newarray("[I", 4, 0)
    st.const4(2, 0)
    st.const4(3, 1)
    st.aput_int(3, 4, 2)
    st.const4(2, 1)
    st.const4(3, 2)
    st.aput_int(3, 4, 2)
    st.const4(2, 2)
    st.const4(3, 3)
    st.aput_int(3, 4, 2)
    st.invoke("static", (ARRAYS, "equals", "([I[I)Z"), [1, 4])
    st.move_result(3)
    st.sput(3, (HELLO, "jEqArrays", "I"))

    # Arrays.toString of other kinds: char[], boolean[], Object[]
    st.const4(0, 2)
    st.newarray("[C", 1, 0)
    st.const16(2, 120)
    st.const4(3, 0)
    st.aput_int(2, 1, 3)
    st.const16(2, 121)
    st.const4(3, 1)
    st.aput_int(2, 1, 3)
    st.invoke("static", (ARRAYS, "toString", "([C)Ljava/lang/String;"), [1])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jCharArr", STR))
    st.const4(0, 2)
    st.newarray("[Z", 1, 0)
    st.const4(2, 0)
    st.const4(3, 1)
    st.aput_int(3, 1, 2)
    st.const4(2, 1)
    st.const4(3, 0)
    st.aput_int(3, 1, 2)
    st.invoke("static", (ARRAYS, "toString", "([Z)Ljava/lang/String;"), [1])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jBoolArr", STR))

    # String[] sorted by Arrays.sort(Object[]) and printed by toString
    st.const4(0, 3)
    st.newarray("[Ljava/lang/String;", 1, 0)
    st.const_string(2, "b")
    st.const4(3, 0)
    st.aput(2, 1, 3)
    st.const_string(2, "a")
    st.const4(3, 1)
    st.aput(2, 1, 3)
    st.const_string(2, "c")
    st.const4(3, 2)
    st.aput(2, 1, 3)
    st.invoke("static", (ARRAYS, "sort", "([Ljava/lang/Object;)V"), [1])
    st.invoke("static", (ARRAYS, "toString", "([Ljava/lang/Object;)Ljava/lang/String;"), [1])
    st.move_result_object(0)
    st.sput_object(0, (HELLO, "jStrSort", STR))

    # Character: the ASCII classes and the case mapping
    st.const16(0, 55)
    st.invoke("static", (CHARACTER, "isDigit", "(C)Z"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jCharDigit", "I"))
    st.const16(0, 120)
    st.invoke("static", (CHARACTER, "isLetter", "(C)Z"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jCharLetter", "I"))
    st.const16(0, 9)
    st.invoke("static", (CHARACTER, "isWhitespace", "(C)Z"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jCharSpace", "I"))
    st.const16(0, 113)
    st.invoke("static", (CHARACTER, "toUpperCase", "(C)C"), [0])
    st.move_result(0)
    st.invoke("static", (CHARACTER, "toString", "(C)Ljava/lang/String;"), [0])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jCharUpper", STR))
    st.const16(0, 65)
    st.const16(1, 16)
    st.invoke("static", (CHARACTER, "digit", "(CI)I"), [0, 1])
    st.move_result(2)
    st.sput(2, (HELLO, "jCharDigitVal", "I"))

    # System.getProperty for the keys startup code reads
    st.const_string(0, "line.separator")
    st.invoke("static", (SYSTEM, "getProperty", "(Ljava/lang/String;)Ljava/lang/String;"), [0])
    st.move_result_object(1)
    st.const_string(2, "\n")
    st.invoke("virtual", (STR, "equals", "(Ljava/lang/Object;)Z"), [1, 2])
    st.move_result(3)
    st.sput(3, (HELLO, "jProp", "I"))
    st.const_string(0, "file.separator")
    st.invoke("static", (SYSTEM, "getProperty", "(Ljava/lang/String;)Ljava/lang/String;"), [0])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jPropFile", STR))
    st.const_string(0, "os.name")
    st.invoke("static", (SYSTEM, "getProperty", "(Ljava/lang/String;)Ljava/lang/String;"), [0])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jPropOs", STR))

    # System.out / System.err: sget-object of the static field, then the
    # virtual print calls the framework's log path answers.
    st.sget_object(0, (SYSTEM, "out", PRINTSTREAM))
    st.const_string(1, "startup: out")
    st.invoke("virtual", (PRINTSTREAM, "println", "(Ljava/lang/String;)V"), [0, 1])
    st.const16(1, 42)
    st.invoke("virtual", (PRINTSTREAM, "println", "(I)V"), [0, 1])
    st.const4(3, 1)
    st.sput(3, (HELLO, "jSysOut", "I"))
    st.sget_object(0, (SYSTEM, "err", PRINTSTREAM))
    st.const_string(1, "startup: err")
    st.invoke("virtual", (PRINTSTREAM, "println", "(Ljava/lang/String;)V"), [0, 1])
    st.invoke("virtual", (PRINTSTREAM, "flush", "()V"), [0])
    st.const4(3, 1)
    st.sput(3, (HELLO, "jSysErr", "I"))

    # java.util.Objects.equals
    st.const_string(0, "a")
    st.const_string(1, "a")
    st.invoke("static", (OBJECTS, "equals", "(Ljava/lang/Object;Ljava/lang/Object;)Z"), [0, 1])
    st.move_result(2)
    st.sput(2, (HELLO, "jObjEq", "I"))

    # java.util.Objects.requireNonNull
    st.const_string(0, "x")
    st.invoke("static", (OBJECTS, "requireNonNull", "(Ljava/lang/Object;)Ljava/lang/Object;"), [0])
    st.move_result_object(0)
    st.invoke("virtual", (STR, "length", "()I"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jObjReq", "I"))

    # java.util.Objects.deepEquals on Object[]
    st.const4(1, 2)
    st.newarray("[Ljava/lang/Object;", 2, 1)
    st.const_string(3, "hi")
    st.const4(4, 0)
    st.aput(3, 2, 4)
    st.const_string(3, "hi")
    st.const4(4, 1)
    st.aput(3, 2, 4)
    st.const4(1, 2)
    st.newarray("[Ljava/lang/Object;", 3, 1)
    st.const_string(4, "hi")
    st.const4(5, 0)
    st.aput(4, 3, 5)
    st.const_string(4, "hi")
    st.const4(5, 1)
    st.aput(4, 3, 5)
    st.invoke("static", (OBJECTS, "deepEquals", "(Ljava/lang/Object;Ljava/lang/Object;)Z"), [2, 3])
    st.move_result(4)
    st.sput(4, (HELLO, "jObjDeep", "I"))

    # java.util.Arrays binarySearch
    st.const4(1, 3)
    st.newarray("[I", 2, 1)
    st.const4(3, 0)
    st.const16(4, 10)
    st.aput(4, 2, 3)
    st.const4(3, 1)
    st.const16(4, 20)
    st.aput(4, 2, 3)
    st.const4(3, 2)
    st.const16(4, 30)
    st.aput(4, 2, 3)
    st.const16(3, 20)
    st.invoke("static", (ARRAYS, "binarySearch", "([II)I"), [2, 3])
    st.move_result(4)
    st.sput(4, (HELLO, "jArrBs", "I"))

    # java.util.Arrays deepEquals
    st.const4(1, 1)
    st.newarray("[Ljava/lang/Object;", 2, 1)
    st.const_string(3, "x")
    st.const4(4, 0)
    st.aput(3, 2, 4)
    st.const4(1, 1)
    st.newarray("[Ljava/lang/Object;", 3, 1)
    st.const_string(4, "x")
    st.const4(5, 0)
    st.aput(4, 3, 5)
    st.invoke("static", (ARRAYS, "deepEquals", "([Ljava/lang/Object;[Ljava/lang/Object;)Z"), [2, 3])
    st.move_result(4)
    st.sput(4, (HELLO, "jDeepEq", "I"))

    # java.util.Arrays asList
    st.const4(1, 1)
    st.newarray("[Ljava/lang/Object;", 2, 1)
    st.const_string(3, "z")
    st.const4(4, 0)
    st.aput(3, 2, 4)
    st.invoke("static", (ARRAYS, "asList", "([Ljava/lang/Object;)Ljava/util/List;"), [2])
    st.move_result_object(2)
    st.invoke("virtual", (LIST, "size", "()I"), [2])
    st.move_result(3)
    st.sput(3, (HELLO, "jCollSize", "I"))

    # java.util.LinkedList
    st.newinst(LINKEDLIST, 0)
    st.const_string(1, "first")
    st.invoke("virtual", (LINKEDLIST, "add", "(Ljava/lang/Object;)Z"), [0, 1])
    st.invoke("virtual", (LINKEDLIST, "getFirst", "()Ljava/lang/Object;"), [0])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jListFirst", STR))

    # java.util.Collections.min
    st.const4(1, 3)
    st.newarray("[Ljava/lang/Object;", 2, 1)
    # build list via asList then min
    st.const_string(3, "b")
    st.const4(4, 0)
    st.aput(3, 2, 4)
    st.const_string(3, "a")
    st.const4(4, 1)
    st.aput(3, 2, 4)
    st.const_string(3, "c")
    st.const4(4, 2)
    st.aput(3, 2, 4)
    st.invoke("static", (ARRAYS, "asList", "([Ljava/lang/Object;)Ljava/util/List;"), [2])
    st.move_result_object(2)
    st.invoke("static", (COLLECTIONS, "min", "(Ljava/util/List;)Ljava/lang/Object;"), [2])
    st.move_result_object(2)
    st.invoke("virtual", (STR, "length", "()I"), [2])  # min is "a" length 1
    st.move_result(3)
    st.sput(3, (HELLO, "jCollMin", "I"))

    # java.util.Comparator.naturalOrder + compare
    st.invoke("static", (COMPARATOR, "naturalOrder", "()Ljava/util/Comparator;"), [])
    st.move_result_object(0)
    st.const_string(1, "a")
    st.const_string(2, "b")
    st.invoke("virtual", (COMPARATOR, "compare", "(Ljava/lang/Object;Ljava/lang/Object;)I"), [0, 1, 2])
    st.move_result(3)
    st.sput(3, (HELLO, "jComp", "I"))

    # Vector
    st.newinst(VECTOR, 0)
    st.const_string(1, "v")
    st.invoke("virtual", (VECTOR, "add", "(Ljava/lang/Object;)Z"), [0, 1])
    st.invoke("virtual", (VECTOR, "size", "()I"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jVecSize", "I"))

    # Stack
    st.newinst(STACK, 0)
    st.const_string(1, "top")
    st.invoke("virtual", (STACK, "push", "(Ljava/lang/Object;)Ljava/lang/Object;"), [0, 1])
    st.invoke("virtual", (STACK, "size", "()I"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jStackSize", "I"))
    st.invoke("virtual", (STACK, "peek", "()Ljava/lang/Object;"), [0])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jStackTop", STR))

    # Properties
    st.newinst(PROPS, 0)
    st.const_string(1, "k")
    st.const_string(2, "val")
    st.invoke("virtual", (PROPS, "setProperty", "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/Object;"), [0, 1, 2])
    st.const_string(1, "k")
    st.invoke("virtual", (PROPS, "getProperty", "(Ljava/lang/String;)Ljava/lang/String;"), [0, 1])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jPropVal", STR))

    # StringTokenizer
    st.const_string(0, "a b c")
    st.newinst(STRTOK, 1)
    st.invoke("direct", (STRTOK, "<init>", "(Ljava/lang/String;)V"), [1, 0])
    st.invoke("virtual", (STRTOK, "countTokens", "()I"), [1])
    st.move_result(2)
    st.sput(2, (HELLO, "jTokCount", "I"))
    st.invoke("virtual", (STRTOK, "nextToken", "()Ljava/lang/String;"), [1])
    st.move_result_object(2)
    st.sput_object(2, (HELLO, "jTokNext", STR))

    # regex
    st.const_string(0, "a(b)c")
    st.invoke("static", (PATTERN, "compile", "(Ljava/lang/String;)Ljava/util/regex/Pattern;"), [0])
    st.move_result_object(0)
    st.const_string(1, "abc")
    st.invoke("virtual", (PATTERN, "matcher", "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;"), [0, 1])
    st.move_result_object(1)
    st.invoke("virtual", (MATCHER, "matches", "()Z"), [1])
    st.move_result(2)
    st.sput(2, (HELLO, "jRegexMatches", "I"))
    st.const4(2, 1)
    st.invoke("virtual", (MATCHER, "group", "(I)Ljava/lang/String;"), [1, 2])
    st.move_result_object(2)
    st.sput_object(2, (HELLO, "jRegexGroup", STR))
    # replaceAll
    st.const_string(0, "a(b)c")
    st.invoke("static", (PATTERN, "compile", "(Ljava/lang/String;)Ljava/util/regex/Pattern;"), [0])
    st.move_result_object(0)
    st.const_string(1, "abc xyz")
    st.invoke("virtual", (PATTERN, "matcher", "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;"), [0, 1])
    st.move_result_object(1)
    st.const_string(2, "X")
    st.invoke("virtual", (MATCHER, "replaceAll", "(Ljava/lang/String;)Ljava/lang/String;"), [1, 2])
    st.move_result_object(2)
    st.sput_object(2, (HELLO, "jRegexReplace", STR))

    # java.io in-memory streams
    # ByteArrayOutputStream
    st.newinst(BAOS, 0)
    st.invoke("direct", (BAOS, "<init>", "()V"), [0])
    st.const16(1, 104)
    st.invoke("virtual", (BAOS, "write", "(I)V"), [0, 1])
    st.const16(1, 105)
    st.invoke("virtual", (BAOS, "write", "(I)V"), [0, 1])
    st.invoke("virtual", (BAOS, "size", "()I"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jBaosSize", "I"))
    st.invoke("virtual", (BAOS, "toString", "()Ljava/lang/String;"), [0])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jBaosStr", STR))

    # ByteArrayInputStream
    st.const4(0, 2)
    st.newarray("[B", 1, 0)
    st.const16(2, 104)
    st.const4(3, 0)
    st.aput(2, 1, 3)
    st.const16(2, 105)
    st.const4(3, 1)
    st.aput(2, 1, 3)
    st.newinst(BAIS, 0)
    st.invoke("direct", (BAIS, "<init>", "([B)V"), [0, 1])
    st.invoke("virtual", (BAIS, "read", "()I"), [0])
    st.move_result(1)
    st.sput(1, (HELLO, "jBaisRead", "I"))

    # StringReader + ready
    st.const_string(0, "hi")
    st.newinst(SR, 1)
    st.invoke("direct", (SR, "<init>", "(Ljava/lang/String;)V"), [1, 0])
    st.invoke("virtual", (SR, "ready", "()Z"), [1])
    st.move_result(2)
    st.sput(2, (HELLO, "jSrReady", "Z"))

    # BufferedReader.readLine
    st.const_string(0, "a\nb")
    st.newinst(SR, 1)
    st.invoke("direct", (SR, "<init>", "(Ljava/lang/String;)V"), [1, 0])
    st.newinst(BR, 2)
    st.invoke("direct", (BR, "<init>", "(Ljava/io/Reader;)V"), [2, 1])
    st.invoke("virtual", (BR, "readLine", "()Ljava/lang/String;"), [2])
    st.move_result_object(3)
    st.sput_object(3, (HELLO, "jBrLine", STR))

    # BufferedWriter -> StringWriter
    st.const_string(0, "")
    st.newinst(SW, 3)
    st.invoke("direct", (SW, "<init>", "()V"), [3])
    st.newinst(BW, 0)
    st.invoke("direct", (BW, "<init>", "(Ljava/io/Writer;)V"), [0, 3])
    st.const_string(1, "hi")
    st.invoke("virtual", (BW, "write", "(Ljava/lang/String;)V"), [0, 1])
    st.invoke("virtual", (BW, "flush", "()V"), [0])
    st.invoke("virtual", (SW, "toString", "()Ljava/lang/String;"), [3])
    st.move_result_object(1)
    st.sput_object(1, (HELLO, "jBwStr", STR))

    # file-backed streams roundtrip
    st.const_string(0, "/tmp/rt_pw_test.txt")
    st.newinst(PW, 1)
    st.invoke("direct", (PW, "<init>", "(Ljava/lang/String;)V"), [1, 0])
    st.const_string(2, "pw:")
    st.invoke("virtual", (PW, "print", "(Ljava/lang/String;)V"), [1, 2])
    st.const16(2, 42)
    st.invoke("virtual", (PW, "println", "(I)V"), [1, 2])
    st.invoke("virtual", (PW, "close", "()V"), [1])

    # read file back via FileInputStream + InputStreamReader + BufferedReader
    st.const_string(0, "/tmp/rt_pw_test.txt")
    st.newinst(FIS, 1)
    st.invoke("direct", (FIS, "<init>", "(Ljava/lang/String;)V"), [1, 0])
    st.newinst(ISR, 2)
    st.invoke("direct", (ISR, "<init>", "(Ljava/io/InputStream;)V"), [2, 1])
    st.newinst(BR, 3)
    st.invoke("direct", (BR, "<init>", "(Ljava/io/Reader;)V"), [3, 2])
    st.invoke("virtual", (BR, "readLine", "()Ljava/lang/String;"), [3])
    st.move_result_object(4)
    st.sput_object(4, (HELLO, "jFileRoundtrip", STR))

    # PrintWriter toString via StringWriter
    st.newinst(SW, 5)
    st.invoke("direct", (SW, "<init>", "()V"), [5])
    st.newinst(PW, 1)
    st.invoke("direct", (PW, "<init>", "(Ljava/io/Writer;)V"), [1, 5])
    st.const_string(2, "X")
    st.invoke("virtual", (PW, "print", "(Ljava/lang/String;)V"), [1, 2])
    st.const16(2, 7)
    st.invoke("virtual", (PW, "println", "(I)V"), [1, 2])
    st.invoke("virtual", (SW, "toString", "()Ljava/lang/String;"), [5])
    st.move_result_object(4)
    st.sput_object(4, (HELLO, "jPwText", STR))

    # Calendar/TimeZone proof
    st.invoke("static", (TZ, "getDefault", "()Ljava/util/TimeZone;"), [])
    st.move_result_object(6)
    st.invoke("virtual", (TZ, "getID", "()Ljava/lang/String;"), [6])
    st.move_result_object(4)
    st.sput_object(4, (HELLO, "jTzId", STR))

    st.invoke("static", (CAL, "getInstance", "()Ljava/util/Calendar;"), [])
    st.move_result_object(6)
    st.const16(2, 2026)
    st.const16(3, 11)
    st.const16(4, 3)
    st.invoke("virtual", (CAL, "set", "(III)V"), [6, 2, 3, 4])
    st.const16(2, 1)
    st.invoke("virtual", (CAL, "get", "(I)I"), [6, 2])
    st.move_result(7)
    st.sput(7, (HELLO, "jCalYear", "I"))

    # SimpleDateFormat proof
    st.newinst(SDF, 1)
    st.const_string(2, "yyyy-MM-dd HH:mm:ss")
    st.invoke("direct", (SDF, "<init>", "(Ljava/lang/String;)V"), [1, 2])
    st.invoke("static", (CAL, "getInstance", "()Ljava/util/Calendar;"), [])
    st.move_result_object(6)
    st.const16(2, 2026)
    st.const16(3, 11)
    st.const16(4, 3)
    st.invoke("virtual", (CAL, "set", "(III)V"), [6, 2, 3, 4])
    st.invoke("virtual", (CAL, "getTime", "()Ljava/util/Date;"), [6])
    st.move_result_object(3)
    st.invoke("virtual", (SDF, "format", "(Ljava/util/Date;)Ljava/lang/String;"), [1, 3])
    st.move_result_object(4)
    st.sput_object(4, (HELLO, "jSdfText", STR))

    # DataStreams proof
    st.newinst(BAOS, 5)
    st.invoke("direct", (BAOS, "<init>", "()V"), [5])
    st.newinst(DOS, 1)
    st.invoke("direct", (DOS, "<init>", "(Ljava/io/OutputStream;)V"), [1, 5])
    st.const32(2, 0x12345678)
    st.invoke("virtual", (DOS, "writeInt", "(I)V"), [1, 2])
    st.const_string(2, "hi")
    st.invoke("virtual", (DOS, "writeUTF", "(Ljava/lang/String;)V"), [1, 2])
    st.invoke("virtual", (DOS, "flush", "()V"), [1])
    st.invoke("virtual", (DOS, "close", "()V"), [1])
    st.invoke("virtual", (BAOS, "toByteArray", "()[B"), [5])
    st.move_result_object(6)

    st.newinst(BAIS, 7)
    st.invoke("direct", (BAIS, "<init>", "([B)V"), [7, 6])
    st.newinst(DIS, 1)
    st.invoke("direct", (DIS, "<init>", "(Ljava/io/InputStream;)V"), [1, 7])
    st.invoke("virtual", (DIS, "readInt", "()I"), [1])
    st.move_result(2)
    st.sput(2, (HELLO, "jDisInt", "I"))
    st.invoke("virtual", (DIS, "readUTF", "()Ljava/lang/String;"), [1])
    st.move_result_object(4)
    st.sput_object(4, (HELLO, "jDisUtf", STR))
    st.invoke("virtual", (DIS, "close", "()V"), [1])

    # RandomAccessFile proof
    st.const_string(1, "raf-roundtrip.bin")
    st.const_string(2, "rw")
    st.newinst(RAF, 3)
    st.invoke("direct", (RAF, "<init>", "(Ljava/lang/String;Ljava/lang/String;)V"), [3, 1, 2])
    st.const32(4, 0xCAFEBABE)
    st.invoke("virtual", (RAF, "writeInt", "(I)V"), [3, 4])
    st.const_string(4, "raf")
    st.invoke("virtual", (RAF, "writeUTF", "(Ljava/lang/String;)V"), [3, 4])
    st.invoke("virtual", (RAF, "close", "()V"), [3])

    st.const_string(1, "raf-roundtrip.bin")
    st.const_string(2, "r")
    st.newinst(RAF, 3)
    st.invoke("direct", (RAF, "<init>", "(Ljava/lang/String;Ljava/lang/String;)V"), [3, 1, 2])
    st.invoke("virtual", (RAF, "readInt", "()I"), [3])
    st.move_result(4)
    st.sput(4, (HELLO, "jRafInt", "I"))
    st.invoke("virtual", (RAF, "readUTF", "()Ljava/lang/String;"), [3])
    st.move_result_object(4)
    st.sput_object(4, (HELLO, "jRafUtf", STR))
    st.invoke("virtual", (RAF, "close", "()V"), [3])

    # BigInteger proof
    st.const_string(1, "12345678901234567890")
    st.newinst(BI, 2)
    st.invoke("direct", (BI, "<init>", "(Ljava/lang/String;)V"), [2, 1])
    st.invoke("virtual", (BI, "toString", "()Ljava/lang/String;"), [2])
    st.move_result_object(3)
    st.sput_object(3, (HELLO, "jBiText", STR))

    st.return_void()

    d.add_class(STARTUP, OBJ, 1, [], [], [
        ("run", "()V", 0x9, st),
    ])

    d.add_class(TRAP, OBJ, 1, [
        ("copyOk", "I", None),
        ("copyBad", "I", None),
        ("fmtOk", "I", None),
        ("fmtBlocked", "I", None),
        ("nfeOk", "I", None),
        ("nfeCaught", "I", None),
        ("aioOk", "I", None),
        ("aioCaught", "I", None),
        ("nulOk", "I", None),
        ("nulCaught", "I", None),
    ], [], [
        ("run", "()V", 0x9, trap),
        ("run2", "()V", 0x9, trap2),
    ])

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
        ("range", "I", None),
        ("listSize", "I", None),
        ("listFirst", "I", None),
        ("listMiss", "I", None),
        ("lit8Add", "I", None),
        ("lit8Sub", "I", None),
        ("iface", "I", None),
        ("notIface", "I", None),
        ("twice", "I", None),
        ("sum", "I", None),
        ("helper", "I", None),
        ("helper2", "I", None),
        ("wideSum", "J", None),
        ("overlapWide", "J", None),
        ("longCount", "I", None),
        ("longSecond", "J", None),
        ("signByte", "I", None),
        ("convNegLow", "I", None),
        ("convNegHigh", "I", None),
        ("convPos", "I", None),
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
        ("sysMillis", "J", None),
        ("sysNanos", "J", None),
        ("sysCopy", "I", None),
        ("sysCopyText", STR, None),
        ("sysEnv", STR, None),
        ("sysEnvAll", "I", None),
        ("sysBad", "I", None),
        ("sysBadOk", "I", None),
        ("sbFmt", STR, None),
        ("sbIns", STR, None),
        ("sbInsIdx", "I", None),
        ("sbSub", STR, None),
        ("sbBuf", STR, None),
        ("fmt1", STR, None),
        ("fmt2", STR, None),
        ("fmt3", STR, None),
        ("fmtBlocked", "I", None),
        ("fmtOk", "I", None),
        ("listStr", STR, None),
        ("listIdx", "I", None),
        ("listIterSize", "I", None),
        ("listIterGone", "I", None),
        ("listAfter", STR, None),
        ("listAllSize", "I", None),
        ("listLast", "I", None),
        ("listArrLen", "I", None),
        ("listRetainSize", "I", None),
        ("setAllSize", "I", None),
        ("setAllHas", "I", None),
        ("setArrLen", "I", None),
        ("mapDefault", STR, None),
        ("mapAbsent", STR, None),
        ("mapPutAll", "I", None),
        ("mapStr", STR, None),
        ("mapKeyList", STR, None),
        ("mapValues", STR, None),
        ("mapEntryList", STR, None),
        ("mapIterSize", "I", None),
        ("mapIterGone", "I", None),
        ("fillHit", "I", None),
        ("boxEq", "I", None),
        ("boxHash", "I", None),
        ("boxEqCross", "I", None),
        ("dblText", STR, None),
        ("fltText", STR, None),
        ("setIterHas", "I", None),
        ("setIterDone", "I", None),
        ("setCleared", "I", None),
        ("setClearEmpty", "I", None),
        ("setExhaust", "I", None),
        ("rangeCount", "I", None),
        ("switchHit", "I", None),
        ("lambdaTicked", "I", None),
        ("lambdaApplied", "I", None),
        ("lambdaAgain", "I", None),
        ("lambdaUsed", "I", None),
        ("lambdaHits", "I", None),
        ("lambdaLen", "I", None),
        ("lambdaOk", "I", None),
        ("lambdaBlocked", "I", None),
        ("sbText", STR, None),
        ("sbLen", "I", None),
        ("sbReversed", STR, None),
        ("listTextSize", "I", None),
        ("listGet", STR, None),
        ("listHas", "I", None),
        ("listRemoved", "I", None),
        ("listAfterRemove", "I", None),
        ("listIterHas", "I", None),
        ("listIterNext", STR, None),
        ("listIterDone", "I", None),
        ("mapFirst", STR, None),
        ("mapOld", STR, None),
        ("mapOver", STR, None),
        ("mapOverSize", "I", None),
        ("mapNullGet", STR, None),
        ("mapHasValue", "I", None),
        ("mapRemoved", STR, None),
        ("mapGone", STR, None),
        ("mapGoneHas", "I", None),
        ("mapBoxed", STR, None),
        ("mapBoxHas", "I", None),
        ("mapLong", STR, None),
        ("mapLongHas", "I", None),
        ("mapSameString", STR, None),
        ("mapSameHas", "I", None),
        ("mapResized", STR, None),
        ("mapSize", "I", None),
        ("mapKeys", "I", None),
        ("mapEntries", "I", None),
        ("mapEntryLen", "I", None),
        ("mapCleared", "I", None),
        ("mapClearEmpty", "I", None),
        ("splitCount", "I", None),
        ("splitFirst", STR, None),
        ("splitLead", "I", None),
        ("splitLimit", "I", None),
        ("splitBlocked", "I", None),
        ("splitOk", "I", None),
        ("splitRegexCount", "I", None),
        ("splitRegexSecond", STR, None),
        ("regexFound", "I", None),
        ("regexStart", "I", None),
        ("regexGroup", STR, None),
        ("replacedChar", STR, None),
        ("replacedSeq", STR, None),
        ("concatText", STR, None),
        ("cmpText", "I", None),
        ("lastText", "I", None),
        ("indexText", "I", None),
        ("charsLen", "I", None),
        ("charsMid", "I", None),
        ("charText", STR, None),
        ("intFromText", "I", None),
        ("longFromText", "I", None),
        ("hexText", STR, None),
        ("longText", STR, None),
        ("boolText", STR, None),
        ("seed", "I", 42),
        ("msg", STR, "hi"),
        ("mathAbs", "I", None),
        ("mathAbsMin", "I", None),
        ("mathMax", "I", None),
        ("mathMin", "I", None),
        ("mathFloorDiv", "I", None),
        ("mathFloorMod", "I", None),
        ("mathAbsLong", "J", None),
        ("mathMaxLong", "J", None),
        ("mathAbsD", "D", None),
        ("mathCeil", "D", None),
        ("mathFloor", "D", None),
        ("mathMaxZero", "D", None),
        ("mathMinZero", "D", None),
        ("mathSqrt", "D", None),
        ("mathPow", "D", None),
        ("mathSin0", "D", None),
        ("mathCos0", "D", None),
        ("mathToDeg", "D", None),
        ("mathToRad", "D", None),
        ("mathRoundF", "I", None),
        ("mathRoundTie", "J", None),
        ("mathRoundNeg", "J", None),
        ("mathPiRound", "J", None),
        ("mathERound", "J", None),
        ("randInt", "I", None),
        ("randBound", "I", None),
        ("randLong", "J", None),
        ("randDouble", "D", None),
        ("randFloat", "I", None),
        ("randBool", "I", None),
        ("randAgain", "I", None),
        ("randSeed", "I", None),
        ("dateNow", "J", None),
        ("dateText", STR, None),
        ("dateZero", "J", None),
        ("dateSet", "J", None),
        ("bundleCount", "I", None),
        ("bundleBig", "J", None),
        ("bundleName", STR, None),
        ("bundleKey", "I", None),
        ("bundleNoKey", "I", None),
        ("bundleDefault", "I", None),
        ("bundleStrDefault", STR, None),
        ("bundleLongDefault", "J", None),
        ("bundleBool", "I", None),
        ("bundleFloat", "F", None),
        ("bundleDouble", "D", None),
        ("bundleArrLen", "I", None),
        ("bundleArr", STR, None),
        ("bundleSize", "I", None),
        ("bundleSerializable", STR, None),
        ("serializeOk", "I", None),
        ("serializeBlocked", "I", None),
        ("intentCount", "I", None),
        ("intentName", STR, None),
        ("intentHas", "I", None),
        ("intentNoHas", "I", None),
        ("intentDefault", "I", None),
        ("extrasCount", "I", None),
        ("extrasName", STR, None),
        ("jParse", "I", None),
        ("jRadix", "I", None),
        ("jHex", STR, None),
        ("jBin", STR, None),
        ("jOct", STR, None),
        ("jLong", "J", None),
        ("jLongHex", STR, None),
        ("jDblText", STR, None),
        ("jFltText", STR, None),
        ("jBoolParse", "I", None),
        ("jTrim", STR, None),
        ("jUpper", STR, None),
        ("jCmpIC", "I", None),
        ("jEqIC", "I", None),
        ("jRepeat", STR, None),
        ("jIdx", "I", None),
        ("jIdxFrom", "I", None),
        ("jLastIdx", "I", None),
        ("jStartsAt", "I", None),
        ("jSplitCount", "I", None),
        ("jSplitFirst", STR, None),
        ("jSplitLimit", "I", None),
        ("jSortFirst", "I", None),
        ("jSortLast", "I", None),
        ("jFill", "I", None),
        ("jJoin", STR, None),
        ("jCopyLen", "I", None),
        ("jCopyVal", "I", None),
        ("jRangeText", STR, None),
        ("jEqArrays", "I", None),
        ("jCharArr", STR, None),
        ("jBoolArr", STR, None),
        ("jStrSort", STR, None),
        ("jCharDigit", "I", None),
        ("jCharLetter", "I", None),
        ("jCharSpace", "I", None),
        ("jCharUpper", STR, None),
        ("jCharDigitVal", "I", None),
        ("jProp", "I", None),
        ("jPropFile", STR, None),
        ("jPropOs", STR, None),
        ("jSysOut", "I", None),
        ("jSysErr", "I", None),
        ("jObjEq", "I", None),
        ("jObjDeep", "I", None),
        ("jObjReq", "I", None),
        ("jCollSize", "I", None),
        ("jCollMin", "I", None),
        ("jArrBs", "I", None),
        ("jArrDeep", STR, None),
        ("jDeepEq", "I", None),
        ("jListFirst", STR, None),
        ("jComp", "I", None),
        ("jVecSize", "I", None),
        ("jStackSize", "I", None),
        ("jStackTop", STR, None),
        ("jPropVal", STR, None),
        ("jTokCount", "I", None),
        ("jTokNext", STR, None),
        ("jRegexMatches", "I", None),
        ("jRegexGroup", STR, None),
        ("jRegexReplace", STR, None),
        ("jBaosSize", "I", None),
        ("jBaosStr", STR, None),
        ("jBaisRead", "I", None),
        ("jSrReady", "Z", None),
        ("jBrLine", STR, None),
        ("jBwStr", STR, None),
        ("jFileRoundtrip", STR, None),
        ("jPwText", STR, None),
        ("jCalYear", "I", None),
        ("jTzId", STR, None),
        ("jSdfText", STR, None),
        ("jDisInt", "I", None),
        ("jDisUtf", STR, None),
        ("jRafInt", "I", None),
        ("jRafUtf", STR, None),
        ("jBiText", STR, None),
    ], [], [
        ("<init>", "()V", 0x10001, hello_init),
        ("onCreate", "(Landroid/os/Bundle;)V", 0x1, a),
        ("add3", "(III)I", 0x9, add3),
        ("conv", "()V", 0x9, conv),
    ])
    d.add_class(HELPER, OBJ, 1, [], [("base", "I")], [
        ("<init>", "()V", 0x10001, helper_init),
        ("value", "(I)I", 0x1, helper_value),
        ("wide", "(J)J", 0x1, helper_wide),
    ])
    # A static method reached through invoke-static/range: the caller fills
    # v2, v3 and v4 and the callee receives them as v0, v1 and v2.
    impl_init = Asm(1, 1, 1)
    impl_init.invoke("direct", (OBJ, "<init>", "()V"), [0])
    impl_init.return_void()
    d.add_class(GREETER, None, 0x601, [], [], [])
    d.add_class(OTHER, None, 0x601, [], [], [])
    d.add_class(IMPL, OBJ, 1, [], [], [
        ("<init>", "()V", 0x10001, impl_init),
    ], interfaces=(GREETER,))
    d.add_class(HELPER2, HELPER, 1, [], [], [
        ("<init>", "()V", 0x10001, helper2_init),
        ("value", "(I)I", 0x1, helper2_value),
    ])
    # test.Concat proves invoke-custom end to end: the recipe form and
    # makeConcat produce the strings StringConcatFactory produces, and the
    # lambda call site this runtime refuses is caught by the app's own handler
    # instead of aborting it.
    concat = Asm(6, 0, 3)
    concat.const_string(0, "hi")
    concat.invoke_custom(SITE_RECIPE, [0])
    concat.move_result_object(2)
    concat.sput_object(2, (CONCAT, "recipe", STR))
    concat.const_string(0, "x")
    concat.const_string(1, "y")
    concat.invoke_custom(SITE_CONCAT, [0, 1])
    concat.move_result_object(2)
    concat.sput_object(2, (CONCAT, "plain", STR))
    concat.label("try_start")
    concat.invoke_custom(SITE_LAMBDA, [])
    concat.move_result_object(2)
    concat.const4(2, 1)
    concat.sput(2, (CONCAT, "lambdaOk", "I"))
    concat.label("try_end")
    concat.goto("after")
    concat.label("caught")
    concat.const4(2, 1)
    concat.sput(2, (CONCAT, "lambdaBlocked", "I"))
    concat.label("after")
    concat.return_void()
    concat.tries.append(("try_start", "try_end", "caught"))
    concat.typed.append(("Ljava/lang/UnsupportedOperationException;", "caught"))
    d.add_class(CONCAT, OBJ, 1, [
        ("recipe", STR, None),
        ("plain", STR, None),
        ("lambdaOk", "I", None),
        ("lambdaBlocked", "I", None),
    ], [], [
        ("run", "()V", 0x9, concat),
    ])

    # test.Lambdas.run() builds one function object per metafactory shape
    # (no-capture static, captured argument, captured instance method and a
    # boxing instance method reference) and invokes each for real; the
    # altMetafactory call site it also decodes must be refused as a
    # catchable exception instead of aborting.
    lambdas = Asm(8, 0, 4)
    lambdas.invoke_custom(SITE_TICK, [])
    lambdas.move_result_object(7)
    lambdas.invoke("interface", (RUNNABLE, "run", "()V"), [7])
    lambdas.const4(0, 3)
    lambdas.invoke_custom(SITE_ADD, [0])
    lambdas.move_result_object(7)
    lambdas.sput_object(7, (LAMBDAS, "op", OP))
    lambdas.sget_object(7, (LAMBDAS, "op", OP))
    lambdas.const4(1, 5)
    lambdas.invoke("interface", (OP, "apply", "(I)I"), [7, 1])
    lambdas.move_result(2)
    lambdas.sput(2, (HELLO, "lambdaApplied", "I"))
    lambdas.sget_object(7, (LAMBDAS, "op", OP))
    lambdas.const4(1, 7)
    lambdas.invoke("interface", (OP, "apply", "(I)I"), [7, 1])
    lambdas.move_result(2)
    lambdas.sput(2, (HELLO, "lambdaAgain", "I"))
    lambdas.sget_object(7, (LAMBDAS, "op", OP))
    lambdas.const4(1, 1)
    lambdas.invoke("static", (LAMBDAS, "use", "(Ltest/Op;I)I"), [7, 1])
    lambdas.move_result(2)
    lambdas.sput(2, (HELLO, "lambdaUsed", "I"))
    lambdas.newinst(COUNTER, 0)
    lambdas.invoke("direct", (COUNTER, "<init>", "()V"), [0])
    lambdas.invoke_custom(SITE_BUMP, [0])
    lambdas.move_result_object(7)
    lambdas.invoke("interface", (RUNNABLE, "run", "()V"), [7])
    lambdas.invoke_custom(SITE_LENGTH, [])
    lambdas.move_result_object(7)
    lambdas.const_string(1, "hello")
    lambdas.invoke("interface", (FUNCTION, "apply", "(Ljava/lang/Object;)Ljava/lang/Object;"), [7, 1])
    lambdas.move_result_object(3)
    lambdas.invoke("virtual", (INTEGER, "intValue", "()I"), [3])
    lambdas.move_result(2)
    lambdas.sput(2, (HELLO, "lambdaLen", "I"))
    lambdas.label("try_start")
    lambdas.invoke_custom(SITE_LAMBDA, [])
    lambdas.move_result_object(7)
    lambdas.const4(2, 1)
    lambdas.sput(2, (HELLO, "lambdaOk", "I"))
    lambdas.label("try_end")
    lambdas.goto("after")
    lambdas.label("caught")
    lambdas.const4(2, 1)
    lambdas.sput(2, (HELLO, "lambdaBlocked", "I"))
    lambdas.label("after")
    lambdas.return_void()
    lambdas.tries.append(("try_start", "try_end", "caught"))
    lambdas.typed.append(("Ljava/lang/UnsupportedOperationException;", "caught"))

    lambdas_tick = Asm(2, 0, 0)
    lambdas_tick.const4(0, 1)
    lambdas_tick.sput(0, (HELLO, "lambdaTicked", "I"))
    lambdas_tick.return_void()

    lambdas_add = Asm(3, 2, 0)
    lambdas_add.add_int(0, 1, 2)
    lambdas_add.return_(0)

    lambdas_use = Asm(3, 2, 2)
    lambdas_use.invoke("interface", (OP, "apply", "(I)I"), [1, 2])
    lambdas_use.move_result(0)
    lambdas_use.return_(0)

    counter_init = Asm(1, 1, 1)
    counter_init.invoke("direct", (OBJ, "<init>", "()V"), [0])
    counter_init.return_void()

    counter_bump = Asm(3, 1, 0)
    counter_bump.sget(0, (HELLO, "lambdaHits", "I"))
    counter_bump.const4(1, 1)
    counter_bump.add2(0, 1)
    counter_bump.sput(0, (HELLO, "lambdaHits", "I"))
    counter_bump.return_void()

    d.add_class(LAMBDAS, OBJ, 1, [
        ("op", OP, None),
    ], [], [
        ("run", "()V", 0x9, lambdas),
        ("tick", "()V", 0x9, lambdas_tick),
        ("add", "(II)I", 0x9, lambdas_add),
        ("use", "(Ltest/Op;I)I", 0x9, lambdas_use),
    ])
    d.add_class(COUNTER, OBJ, 1, [], [], [
        ("<init>", "()V", 0x10001, counter_init),
        ("bump", "()V", 0x1, counter_bump),
    ])
    d.add_class(OP, OBJ, 0x601, [], [], [
        ("apply", "(I)I", 0x401, None),
    ])

    # StringBuilder and ArrayList are real framework classes now, so Kotlin's
    # "a $b" templates, `new StringBuilder()` + append/toString and a list's
    # add/get/size/contains/remove/iterator run instead of answering null.
    texts = Asm(8, 0, 3)
    texts.newinst("java/lang/StringBuilder", 0)
    texts.invoke("direct", ("java/lang/StringBuilder", "<init>", "()V"), [0])
    texts.const_string(1, "ab")
    texts.invoke("virtual", ("java/lang/StringBuilder", "append",
                            "(Ljava/lang/String;)Ljava/lang/StringBuilder;"), [0, 1])
    texts.move_result_object(0)
    texts.const16(1, 65)
    texts.invoke("virtual", ("java/lang/StringBuilder", "append",
                            "(C)Ljava/lang/StringBuilder;"), [0, 1])
    texts.move_result_object(0)
    texts.const4(1, 7)
    texts.invoke("virtual", ("java/lang/StringBuilder", "append",
                            "(I)Ljava/lang/StringBuilder;"), [0, 1])
    texts.move_result_object(0)
    texts.invoke("virtual", ("java/lang/StringBuilder", "toString", "()Ljava/lang/String;"), [0])
    texts.move_result_object(2)
    texts.sput_object(2, (HELLO, "sbText", STR))
    texts.invoke("virtual", ("java/lang/StringBuilder", "length", "()I"), [0])
    texts.move_result(2)
    texts.sput(2, (HELLO, "sbLen", "I"))
    texts.invoke("virtual", ("java/lang/StringBuilder", "reverse",
                            "()Ljava/lang/StringBuilder;"), [0])
    texts.move_result_object(0)
    texts.invoke("virtual", ("java/lang/StringBuilder", "toString", "()Ljava/lang/String;"), [0])
    texts.move_result_object(2)
    texts.sput_object(2, (HELLO, "sbReversed", STR))

    texts.newinst("java/util/ArrayList", 0)
    texts.invoke("direct", ("java/util/ArrayList", "<init>", "()V"), [0])
    texts.const_string(1, "hi")
    texts.invoke("virtual", ("java/util/ArrayList", "add", "(Ljava/lang/Object;)Z"), [0, 1])
    texts.const_string(1, "yo")
    texts.invoke("virtual", ("java/util/ArrayList", "add", "(Ljava/lang/Object;)Z"), [0, 1])
    texts.invoke("virtual", ("java/util/ArrayList", "size", "()I"), [0])
    texts.move_result(2)
    texts.sput(2, (HELLO, "listTextSize", "I"))
    texts.const4(1, 1)
    texts.invoke("virtual", ("java/util/ArrayList", "get", "(I)Ljava/lang/Object;"), [0, 1])
    texts.move_result_object(2)
    texts.sput_object(2, (HELLO, "listGet", STR))
    texts.const_string(1, "hi")
    texts.invoke("virtual", ("java/util/ArrayList", "contains", "(Ljava/lang/Object;)Z"), [0, 1])
    texts.move_result(2)
    texts.sput(2, (HELLO, "listHas", "I"))
    texts.const_string(1, "hi")
    texts.invoke("virtual", ("java/util/ArrayList", "remove", "(Ljava/lang/Object;)Z"), [0, 1])
    texts.move_result(2)
    texts.sput(2, (HELLO, "listRemoved", "I"))
    texts.invoke("virtual", ("java/util/ArrayList", "size", "()I"), [0])
    texts.move_result(2)
    texts.sput(2, (HELLO, "listAfterRemove", "I"))
    texts.invoke("virtual", ("java/util/ArrayList", "iterator", "()Ljava/util/Iterator;"), [0])
    texts.move_result_object(3)
    texts.invoke("virtual", ("java/util/Iterator", "hasNext", "()Z"), [3])
    texts.move_result(2)
    texts.sput(2, (HELLO, "listIterHas", "I"))
    texts.invoke("virtual", ("java/util/Iterator", "next", "()Ljava/lang/Object;"), [3])
    texts.move_result_object(2)
    texts.sput_object(2, (HELLO, "listIterNext", STR))
    texts.invoke("virtual", ("java/util/Iterator", "hasNext", "()Z"), [3])
    texts.move_result(2)
    texts.sput(2, (HELLO, "listIterDone", "I"))

    # String's text helpers and the boxed parse/format helpers a startup
    # uses: split on a literal separator (a regular expression is a
    # catchable refusal), replace both forms, concat, compareTo,
    # lastIndexOf, indexOf from an index, toCharArray, and the
    # Integer/Long/Boolean conversions.
    texts.const_string(1, "a,b,,")
    texts.const_string(2, ",")
    texts.invoke("virtual", ("java/lang/String", "split", "(Ljava/lang/String;)[Ljava/lang/String;"), [1, 2])
    texts.move_result_object(4)
    texts.arraylength(5, 4)
    texts.sput(5, (HELLO, "splitCount", "I"))
    texts.const4(5, 0)
    texts.aget_object(3, 4, 5)
    texts.sput_object(3, (HELLO, "splitFirst", STR))
    texts.const_string(1, ",a,b")
    texts.const_string(2, ",")
    texts.invoke("virtual", ("java/lang/String", "split", "(Ljava/lang/String;)[Ljava/lang/String;"), [1, 2])
    texts.move_result_object(4)
    texts.arraylength(5, 4)
    texts.sput(5, (HELLO, "splitLead", "I"))
    texts.const_string(1, "a,b,,")
    texts.const_string(2, ",")
    texts.const4(3, -1)
    texts.invoke("virtual", ("java/lang/String", "split", "(Ljava/lang/String;I)[Ljava/lang/String;"),
                 [1, 2, 3])
    texts.move_result_object(4)
    texts.arraylength(5, 4)
    texts.sput(5, (HELLO, "splitLimit", "I"))
    # a regular-expression separator: \d is a digit class, not a literal 'd'
    texts.const_string(1, "a1b")
    texts.const_string(2, "\\d")
    texts.label("split_try")
    texts.invoke("virtual", ("java/lang/String", "split", "(Ljava/lang/String;)[Ljava/lang/String;"), [1, 2])
    texts.move_result_object(4)
    texts.arraylength(5, 4)
    texts.sput(5, (HELLO, "splitRegexCount", "I"))
    texts.const4(5, 1)
    texts.aget_object(3, 4, 5)
    texts.sput_object(3, (HELLO, "splitRegexSecond", STR))
    texts.const4(3, 1)
    texts.sput(3, (HELLO, "splitOk", "I"))
    texts.label("split_end")
    texts.goto("split_after")
    texts.label("split_handler")
    texts.const4(3, 1)
    texts.sput(3, (HELLO, "splitBlocked", "I"))
    texts.label("split_after")
    # java.util.regex the way a title uses it: compile, matcher, find, group
    texts.const_string(1, "v[0-9]+")
    texts.invoke("static", ("java/util/regex/Pattern", "compile",
                            "(Ljava/lang/String;)Ljava/util/regex/Pattern;"), [1])
    texts.move_result_object(2)
    texts.const_string(3, "app v12 beta")
    texts.invoke("virtual", ("java/util/regex/Pattern", "matcher",
                             "(Ljava/lang/CharSequence;)Ljava/util/regex/Matcher;"), [2, 3])
    texts.move_result_object(4)
    texts.invoke("virtual", ("java/util/regex/Matcher", "find", "()Z"), [4])
    texts.move_result(5)
    texts.sput(5, (HELLO, "regexFound", "I"))
    texts.invoke("virtual", ("java/util/regex/Matcher", "start", "()I"), [4])
    texts.move_result(5)
    texts.sput(5, (HELLO, "regexStart", "I"))
    texts.invoke("virtual", ("java/util/regex/Matcher", "group", "()Ljava/lang/String;"), [4])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "regexGroup", STR))
    texts.const_string(1, "Hello")
    texts.const16(2, 108)
    texts.const16(3, 76)
    texts.invoke("virtual", ("java/lang/String", "replace", "(CC)Ljava/lang/String;"), [1, 2, 3])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "replacedChar", STR))
    texts.const_string(1, "Hello")
    texts.const_string(2, "ll")
    texts.const_string(3, "LL")
    texts.invoke("virtual", ("java/lang/String", "replace",
                             "(Ljava/lang/CharSequence;Ljava/lang/CharSequence;)Ljava/lang/String;"),
                 [1, 2, 3])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "replacedSeq", STR))
    texts.const_string(1, "ab")
    texts.const_string(2, "cd")
    texts.invoke("virtual", ("java/lang/String", "concat", "(Ljava/lang/String;)Ljava/lang/String;"),
                 [1, 2])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "concatText", STR))
    texts.const_string(1, "apple")
    texts.const_string(2, "banana")
    texts.invoke("virtual", ("java/lang/String", "compareTo", "(Ljava/lang/String;)I"), [1, 2])
    texts.move_result(3)
    texts.sput(3, (HELLO, "cmpText", "I"))
    texts.const_string(1, "Hello")
    texts.const_string(2, "l")
    texts.invoke("virtual", ("java/lang/String", "lastIndexOf", "(Ljava/lang/String;)I"), [1, 2])
    texts.move_result(3)
    texts.sput(3, (HELLO, "lastText", "I"))
    texts.const_string(1, "Hello")
    texts.const_string(2, "l")
    texts.const4(3, 3)
    texts.invoke("virtual", ("java/lang/String", "indexOf", "(Ljava/lang/String;I)I"), [1, 2, 3])
    texts.move_result(3)
    texts.sput(3, (HELLO, "indexText", "I"))
    texts.const_string(1, "abc")
    texts.invoke("virtual", ("java/lang/String", "toCharArray", "()[C"), [1])
    texts.move_result_object(4)
    texts.arraylength(5, 4)
    texts.sput(5, (HELLO, "charsLen", "I"))
    texts.const4(5, 1)
    texts.aget(3, 4, 5)
    texts.sput(3, (HELLO, "charsMid", "I"))
    texts.const16(1, 90)
    texts.invoke("static", ("java/lang/String", "valueOf", "(C)Ljava/lang/String;"), [1])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "charText", STR))
    texts.const_string(1, "42")
    texts.invoke("static", (INTEGER, "valueOf", "(Ljava/lang/String;)Ljava/lang/Integer;"), [1])
    texts.move_result_object(3)
    texts.invoke("virtual", (INTEGER, "intValue", "()I"), [3])
    texts.move_result(3)
    texts.sput(3, (HELLO, "intFromText", "I"))
    texts.const_string(1, "-7")
    texts.invoke("static", ("Ljava/lang/Long;", "valueOf", "(Ljava/lang/String;)Ljava/lang/Long;"), [1])
    texts.move_result_object(3)
    texts.invoke("virtual", ("Ljava/lang/Long;", "intValue", "()I"), [3])
    texts.move_result(3)
    texts.sput(3, (HELLO, "longFromText", "I"))
    texts.const16(1, 255)
    texts.invoke("static", (INTEGER, "toHexString", "(I)Ljava/lang/String;"), [1])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "hexText", STR))
    texts.const_wide16(4, 9)
    texts.invoke("static", ("Ljava/lang/Long;", "toString", "(J)Ljava/lang/String;"), [4, 5])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "longText", STR))
    texts.const4(1, 1)
    texts.invoke("static", ("Ljava/lang/Boolean;", "toString", "(Z)Ljava/lang/String;"), [1])
    texts.move_result_object(3)
    texts.sput_object(3, (HELLO, "boolText", STR))
    texts.return_void()
    texts.tries.append(("split_try", "split_end", "split_handler"))
    texts.typed.append(("Ljava/lang/UnsupportedOperationException;", "split_handler"))
    d.add_class(TEXTS, OBJ, 1, [], [], [
        ("run", "()V", 0x9, texts),
    ])

    # java.util.HashMap is a real framework class now, so a map a startup
    # builds in onCreate answers its previous value from put, its stored
    # values from get, and iterates the keys and entries that are in it.
    PUT = "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"
    GET = "(Ljava/lang/Object;)Ljava/lang/Object;"
    maps = Asm(10, 0, 3)
    maps.newinst("java/util/HashMap", 0)
    maps.invoke("direct", (HMAP, "<init>", "()V"), [0])
    maps.const_string(1, "one")
    maps.const_string(2, "1")
    maps.invoke("virtual", (HMAP, "put", PUT), [0, 1, 2])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapFirst", STR))
    maps.const_string(1, "one")
    maps.const_string(2, "uno")
    maps.invoke("virtual", (HMAP, "put", PUT), [0, 1, 2])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapOld", STR))
    maps.const_string(1, "one")
    maps.invoke("virtual", (HMAP, "get", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapOver", STR))
    maps.invoke("virtual", (HMAP, "size", "()I"), [0])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapOverSize", "I"))
    # a null key is one key, as HashMap allows
    maps.const4(1, 0)
    maps.const_string(2, "n")
    maps.invoke("virtual", (HMAP, "put", PUT), [0, 1, 2])
    maps.move_result_object(3)
    maps.const4(1, 0)
    maps.invoke("virtual", (HMAP, "get", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapNullGet", STR))
    maps.const_string(1, "n")
    maps.invoke("virtual", (HMAP, "containsValue", "(Ljava/lang/Object;)Z"), [0, 1])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapHasValue", "I"))
    # remove answers the removed value, then the key is gone
    maps.const_string(1, "one")
    maps.invoke("virtual", (HMAP, "remove", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapRemoved", STR))
    maps.const_string(1, "one")
    maps.invoke("virtual", (HMAP, "get", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapGone", STR))
    maps.const_string(1, "one")
    maps.invoke("virtual", (HMAP, "containsKey", "(Ljava/lang/Object;)Z"), [0, 1])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapGoneHas", "I"))
    # boxed keys compare by value, and an equal Long is a different key
    maps.const4(1, 7)
    maps.invoke("static", (INTEGER, "valueOf", "(I)Ljava/lang/Integer;"), [1])
    maps.move_result_object(1)
    maps.const_string(2, "seven")
    maps.invoke("virtual", (HMAP, "put", PUT), [0, 1, 2])
    maps.move_result_object(3)
    maps.const4(1, 7)
    maps.invoke("static", (INTEGER, "valueOf", "(I)Ljava/lang/Integer;"), [1])
    maps.move_result_object(1)
    maps.invoke("virtual", (HMAP, "containsKey", "(Ljava/lang/Object;)Z"), [0, 1])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapBoxHas", "I"))
    maps.const4(1, 7)
    maps.invoke("static", (INTEGER, "valueOf", "(I)Ljava/lang/Integer;"), [1])
    maps.move_result_object(1)
    maps.invoke("virtual", (HMAP, "get", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapBoxed", STR))
    maps.const_wide16(4, 7)
    maps.invoke("static", ("Ljava/lang/Long;", "valueOf", "(J)Ljava/lang/Long;"), [4, 5])
    maps.move_result_object(1)
    maps.invoke("virtual", (HMAP, "containsKey", "(Ljava/lang/Object;)Z"), [0, 1])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapLongHas", "I"))
    maps.const_wide16(4, 7)
    maps.invoke("static", ("Ljava/lang/Long;", "valueOf", "(J)Ljava/lang/Long;"), [4, 5])
    maps.move_result_object(1)
    maps.invoke("virtual", (HMAP, "get", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapLong", STR))
    # an equal-but-distinct String instance finds the stored entry
    maps.newinst("java/lang/String", 1)
    maps.const_string(2, "k")
    maps.invoke("direct", ("java/lang/String", "<init>", "(Ljava/lang/String;)V"), [1, 2])
    maps.const_string(2, "v")
    maps.invoke("virtual", (HMAP, "put", PUT), [0, 1, 2])
    maps.move_result_object(3)
    maps.const_string(1, "k")
    maps.invoke("virtual", (HMAP, "get", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapSameString", STR))
    maps.const_string(1, "k")
    maps.invoke("virtual", (HMAP, "containsKey", "(Ljava/lang/Object;)Z"), [0, 1])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapSameHas", "I"))
    # twenty keys, past the 16-slot table, must all stay reachable
    for i in range(20):
        maps.const16(1, i)  # const4 holds only a four-bit literal
        maps.invoke("static", (INTEGER, "valueOf", "(I)Ljava/lang/Integer;"), [1])
        maps.move_result_object(1)
        maps.const_string(2, "v%d" % i)
        maps.invoke("virtual", (HMAP, "put", PUT), [0, 1, 2])
        maps.move_result_object(3)
    maps.const16(1, 13)  # const4 would sign-extend 13 to -3
    maps.invoke("static", (INTEGER, "valueOf", "(I)Ljava/lang/Integer;"), [1])
    maps.move_result_object(1)
    maps.invoke("virtual", (HMAP, "get", GET), [0, 1])
    maps.move_result_object(3)
    maps.sput_object(3, (HELLO, "mapResized", STR))
    maps.invoke("virtual", (HMAP, "size", "()I"), [0])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapSize", "I"))
    # keySet() and entrySet() iterate every key and every entry
    maps.invoke("virtual", (HMAP, "keySet", "()Ljava/util/Set;"), [0])
    maps.move_result_object(5)
    maps.invoke("virtual", ("java/util/Set", "iterator", "()Ljava/util/Iterator;"), [5])
    maps.move_result_object(6)
    maps.const4(4, 0)
    maps.const4(7, 0)
    maps.label("keyloop")
    maps.invoke("virtual", ("java/util/Iterator", "hasNext", "()Z"), [6])
    maps.move_result(3)
    maps.if_("if-eq", 3, 7, "keydone")
    maps.invoke("virtual", ("java/util/Iterator", "next", "()Ljava/lang/Object;"), [6])
    maps.move_result_object(3)
    maps.add8(4, 4, 1)
    maps.goto("keyloop")
    maps.label("keydone")
    maps.sput(4, (HELLO, "mapKeys", "I"))
    maps.invoke("virtual", (HMAP, "entrySet", "()Ljava/util/Set;"), [0])
    maps.move_result_object(5)
    maps.invoke("virtual", ("java/util/Set", "iterator", "()Ljava/util/Iterator;"), [5])
    maps.move_result_object(6)
    maps.const4(4, 0)
    maps.const4(8, 0)
    maps.const4(7, 0)
    maps.label("entryloop")
    maps.invoke("virtual", ("java/util/Iterator", "hasNext", "()Z"), [6])
    maps.move_result(3)
    maps.if_("if-eq", 3, 7, "entrydone")
    maps.invoke("virtual", ("java/util/Iterator", "next", "()Ljava/lang/Object;"), [6])
    maps.move_result_object(3)
    maps.invoke("virtual", (MAPENTRY, "getValue", "()Ljava/lang/Object;"), [3])
    maps.move_result_object(9)
    maps.invoke("virtual", ("java/lang/String", "length", "()I"), [9])
    maps.move_result(3)
    maps.add2(8, 3)
    maps.add8(4, 4, 1)
    maps.goto("entryloop")
    maps.label("entrydone")
    maps.sput(4, (HELLO, "mapEntries", "I"))
    maps.sput(8, (HELLO, "mapEntryLen", "I"))
    maps.invoke("virtual", (HMAP, "clear", "()V"), [0])
    maps.invoke("virtual", (HMAP, "size", "()I"), [0])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapCleared", "I"))
    maps.invoke("virtual", (HMAP, "isEmpty", "()Z"), [0])
    maps.move_result(3)
    maps.sput(3, (HELLO, "mapClearEmpty", "I"))
    maps.return_void()
    d.add_class(MAPS, OBJ, 1, [], [], [
        ("run", "()V", 0x9, maps),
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
