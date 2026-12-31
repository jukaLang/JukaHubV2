#!/usr/bin/env python3
"""mkinflatevectors.py — compressed-stream fixtures for the inflate check.

Every entry of a real APK that is not stored is DEFLATE, and the streams a
packer writes come from zlib: level 0 through 9, each strategy, every window
size, and multi-block streams from flush points. `inflate_zlib_test.c` decodes
these with the runtime's own decoder (`src/inflate.c`) and requires the bytes
zlib put in, so a stream shape no hand-written fixture covers still cannot
regress.

Usage: mkinflatevectors.py OUT.vectors

Format (little-endian): "INFZ" tag, u32 count; then per vector
    u32 rawLen, u32 compLen, compLen bytes of raw DEFLATE, rawLen bytes of the
    exact output those bytes must decode to.
"""
import random
import struct
import sys
import zlib

WINDOWS = (9, 10, 11, 12, 13, 14, 15)
STRATEGIES = (zlib.Z_DEFAULT_STRATEGY, zlib.Z_FILTERED, zlib.Z_HUFFMAN_ONLY,
              zlib.Z_RLE, zlib.Z_FIXED)


def payloads():
    """The shapes real assets have: text, code-ish runs, incompressible bytes,
    long matches, and the window edge (a repeat at exactly 32768 back)."""
    rnd = random.Random(20261208)
    out = []

    out.append(("empty", b""))
    out.append(("one byte", b"x"))
    out.append(("two bytes", b"ab"))
    for n in (3, 7, 31, 100, 1000, 4096):
        out.append(("run %d" % n, b"a" * n))
    out.append(("alternating", (b"ab" * 400)))
    words = b"the quick brown fox jumps over the lazy dog "
    out.append(("text", words * 120))
    out.append(("binary 100", bytes(rnd.randrange(256) for _ in range(100))))
    out.append(("binary 4096", bytes(rnd.randrange(256) for _ in range(4096))))
    # Incompressible input at and over the 32 KiB window: the entry a decoder
    # with a too-small history or an off-by-one ring reads wrong.
    big = bytes(rnd.randrange(256) for _ in range(40000))
    out.append(("incompressible 40000", big))
    # A match at the largest distance deflate allows: 32768 bytes back.
    head = bytes(rnd.randrange(256) for _ in range(32768))
    out.append(("distance 32768", head + head[:512]))
    # Runs long enough to exercise every length code, 3..258.
    for length in (3, 10, 99, 257, 258):
        out.append(("match %d" % length, bytes(rnd.randrange(256) for _ in range(9)) + b"q" * 300 + b"q" * length))
    # Text with an occasional repeated line, which is what a JSON asset is.
    lines = []
    for i in range(200):
        lines.append(b'{"id": %d, "name": "item %d", "tags": ["a", "b"]}' % (i, i % 7))
    out.append(("json-ish", b"\n".join(lines)))
    return out


def vectors():
    """(raw, comp) for every payload under every level, strategy and window.

    The big payloads (a window's worth and more) are the ones that cost the
    fixture its size, so they are written under the settings a packer actually
    uses — default and filtered at the mid and high levels — while the small
    ones get the full cross product.
    """
    rnd = random.Random(7)
    out = []
    for name, raw in payloads():
        if len(raw) > 8192:
            combos = [(level, strategy, 15) for level in (6, 9) for strategy in STRATEGIES[:2]]
        else:
            combos = [(level, strategy, wbits) for level in range(0, 10) for strategy in STRATEGIES
                      for wbits in WINDOWS]
        for level, strategy, wbits in combos:
            # A window smaller than the stream's farthest distance is not a
            # valid deflate stream for that window; zlib raises, so those are
            # skipped rather than silently wrong.
            try:
                c = zlib.compressobj(level, zlib.DEFLATED, -wbits, 9, strategy)
                comp = c.compress(raw) + c.flush()
            except zlib.error:
                continue
            out.append((raw, comp))
    # Multi-block streams: flush points mid-stream make stored and empty blocks
    # that a single-shot fixture never produces.
    for name, raw in payloads():
        if len(raw) > 8192:
            continue
        for level in (0, 1, 6, 9):
            c = zlib.compressobj(level, zlib.DEFLATED, -15, 9, zlib.Z_DEFAULT_STRATEGY)
            comp = b""
            step = max(1, len(raw) // 5) if raw else 1
            for i in range(0, len(raw), step):
                comp += c.compress(raw[i:i + step])
                comp += c.flush(zlib.Z_SYNC_FLUSH)
            comp += c.flush()
            out.append((raw, comp))
    rnd.shuffle(out)
    return out


def main(argv):
    if len(argv) != 2:
        sys.stderr.write(__doc__)
        return 2
    vs = vectors()
    with open(argv[1], "wb") as f:
        f.write(b"INFZ")
        f.write(struct.pack("<I", len(vs)))
        for raw, comp in vs:
            f.write(struct.pack("<II", len(raw), len(comp)))
            f.write(comp)
            f.write(raw)
    total = sum(len(r) for r, _ in vs)
    print("mkinflatevectors: %d vectors, %d raw bytes -> %s" % (len(vs), total, argv[1]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
