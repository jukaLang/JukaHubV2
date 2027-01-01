#!/usr/bin/env python3
"""jitbench.py — build one small workload APK for the AndroidRT JIT benchmark.

Usage: jitbench.py OUT.apk MODE [ITERATIONS]

MODE picks the inner loop the activity runs once in onCreate:
  arith  int add/mul/add8 (JIT native path)
  field  instance field read/write (helper path)
  array  int[] read/write (helper path)
  call   virtual method call (helper path)
  str    const-string in a loop (helper path)
  long   add-long in a loop (interpreter single-step path)
  div    div-int in a loop (interpreter single-step path)
  dbl    int-to-double + mul-double loop (interpreter single-step path)

The values the loop computes are stored in static fields so no step is dead.
The workload is the same code shape for every mode; only the loop body differs.
"""
import os
import sys
import zipfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import mkdex
from mkdex import Asm

BENCH = "Ltest/BenchActivity;"
ACT = "Landroid/app/Activity;"

MODES = ["arith", "field", "array", "call", "str", "long", "div", "dbl"]


def build(mode, niter):
    d = mkdex.Dex()
    init = Asm(1, 1, 1)
    init.invoke("direct", (ACT, "<init>", "()V"), [0])
    init.return_void()

    value = None
    if mode == "call":
        # value(I)I: registers v0=this, v1=arg
        value = Asm(2, 2, 0)
        value.add8(1, 1, 1)
        value.return_(1)

    body = Asm(8, 2, 0)
    # Every workload method has 8 registers and 2 ins (this=v6, n=v7), so
    # scratch registers are v0..v5 and the loop bound is always v7.
    if mode == "arith":
        # v0=i, v1=acc, v2=3
        body.const4(0, 0)
        body.const16(1, 1)
        body.const4(2, 3)
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        body.add2(1, 0)
        body.mul2(1, 2)
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.sput(1, (BENCH, "result", "I"))
    elif mode == "field":
        # v0=i, v1=temp, v2=zero
        body.const4(0, 0)
        body.const4(2, 0)
        body.iput(2, 6, (BENCH, "f", "I"))
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        body.iget(1, 6, (BENCH, "f", "I"))
        body.add8(1, 1, 1)
        body.iput(1, 6, (BENCH, "f", "I"))
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.iget(1, 6, (BENCH, "f", "I"))
        body.sput(1, (BENCH, "result", "I"))
    elif mode == "array":
        # v0=i, v1=idx, v2=16, v3=arr, v4=15, v5=val
        body.const16(2, 16)
        body.newarray("[I", 3, 2)
        body.const4(0, 0)
        body.const16(4, 15)
        body.const4(5, 1)
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        # and-int v1, v0, v4  (23x encoding)
        body.raw([0x95 | (1 << 8), 0 | (4 << 8)])
        body.aput_int(5, 3, 1)
        body.aget(5, 3, 1)
        body.add8(5, 5, 1)
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.aget(5, 3, 1)
        body.sput(5, (BENCH, "result", "I"))
    elif mode == "call":
        # v0=i, v1=ret
        body.const4(0, 0)
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        body.invoke("virtual", (BENCH, "value", "(I)I"), [6, 0])
        body.move_result(1)
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.sput(1, (BENCH, "result", "I"))
    elif mode == "str":
        # v0=i, v1=string
        body.const4(0, 0)
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        body.const_string(1, "benchTagConstant")
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.sput_object(1, (BENCH, "lastTag", "Ljava/lang/String;"))
    elif mode == "long":
        # v0=i, v1/v2=acc, v3/v4=1L
        body.const4(0, 0)
        body.const_wide16(1, 0)
        body.const_wide16(3, 1)
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        body.add_long2(1, 3)
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.sput_wide(1, (BENCH, "resultLong", "J"))
    elif mode == "div":
        # v0=i, v1=acc(1), v2=3
        body.const4(0, 0)
        body.const16(1, 1)
        body.const4(2, 3)
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        body.div_int(1, 1, 2)
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.sput(1, (BENCH, "result", "I"))
    elif mode == "dbl":
        # v0=i, v1/v2=acc double, v3/v4=tmp
        body.const4(0, 0)
        body.const16(1, 7)
        body.int_to_double(1, 1)
        body.const16(3, 3)
        body.int_to_double(3, 3)
        body.label("loop")
        body.if_("if-ge", 0, 7, "done")
        body.mul_double(1, 3)
        body.add8(0, 0, 1)
        body.goto("loop")
        body.label("done")
        body.sput_wide(1, (BENCH, "resultD", "D"))
    else:
        raise SystemExit("unknown mode: %s" % mode)
    body.return_void()

    on_create = Asm(8, 2, 0)
    # v6=this, v7=bundle; v1=iteration count
    on_create.const32(1, niter)
    on_create.invoke("virtual", (BENCH, "work", "(I)V"), [6, 1])
    on_create.return_void()

    methods = [
        ("<init>", "()V", 0x10001, init),
        ("onCreate", "(Landroid/os/Bundle;)V", 0x1, on_create),
        ("work", "(I)V", 0x1, body),
    ]
    if value is not None:
        methods.append(("value", "(I)I", 0x1, value))
    d.add_class(BENCH, ACT, 1,
                [("result", "I", None), ("resultLong", "J", None),
                 ("resultD", "D", None),
                 ("lastTag", "Ljava/lang/String;", None)],
                [("f", "I")],
                methods)
    d.finish()
    return d.dex


def main(argv):
    if len(argv) not in (3, 4):
        sys.stderr.write(__doc__)
        return 2
    mode = argv[2]
    if mode not in MODES:
        sys.stderr.write("unknown mode %r, want one of %s\n" % (mode, ", ".join(MODES)))
        return 2
    niter = int(argv[3]) if len(argv) == 4 else 200000
    dex = build(mode, niter)
    manifest = mkdex.axml_manifest("test.BenchActivity")
    with zipfile.ZipFile(argv[1], "w", zipfile.ZIP_STORED) as z:
        z.writestr("AndroidManifest.xml", manifest)
        z.writestr("classes.dex", dex)
    print("jitbench: %s mode=%s n=%d (%d bytes)" % (argv[1], mode, niter, len(dex)))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
