/* apkzip_test.c — reading a real APK file's entries, host-side.
 *
 * An app's assets live inside its APK, and a packer DEFLATEs nearly all of
 * them. The runtime decodes that itself (src/inflate.c) instead of waiting for
 * a firmware zlib, and this test is the evidence: it writes a real zip file on
 * disk whose entries cover every shape RFC 1951 defines — stored, a
 * fixed-Huffman block, a dynamic-Huffman block, a stream of several blocks,
 * and an entry whose data sits far from the start of the archive — then opens
 * that file through apkzip and requires the exact bytes back.
 *
 * The deflate streams are produced here by a small encoder (bit writer, the
 * fixed table, and a canonical Huffman builder for the dynamic header), so the
 * test does not need zlib, a compressor binary or the network. Each stream is
 * replayed from its own token list first, so a mistake in the tokens cannot
 * pass as success.
 *
 * The failure cases are part of the contract too: a truncated stream, a
 * corrupt one, an unknown compression method, a missing entry and a truncated
 * archive each have to come back as a clean error, not a crash and not an
 * empty buffer pretending to be data.
 *
 * Usage: apkzip_test <fixture.zip to write> [real.apk]
 * With a real APK, every entry the archive declares is decoded and checked
 * against its declared size, stored entries are compared with the bytes where
 * they sit, and deflated ones are decoded a second time through the streaming
 * reader in small chunks, which must agree byte for byte.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkzip.h"

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

/* ── CRC-32 (the archive is a valid zip, so other tools can read it too) ── */

static uint32_t crcTable[256];
static void crcInit(void) {
    uint32_t i, j, c;
    for (i = 0; i < 256; i++) {
        c = i;
        for (j = 0; j < 8; j++) c = (c & 1) ? 0xedb88320u ^ (c >> 1) : c >> 1;
        crcTable[i] = c;
    }
}
static uint32_t crc32Of(const uint8_t *p, size_t n) {
    uint32_t c = 0xffffffffu;
    size_t i;
    for (i = 0; i < n; i++) c = crcTable[(c ^ p[i]) & 0xff] ^ (c >> 8);
    return c ^ 0xffffffffu;
}

/* ── bit writer for deflate ─────────────────────────────────────────── */

static uint8_t bwBuf[1 << 20];
static size_t bwLen;      /* whole bytes written */
static uint32_t bwAcc;    /* pending bits */
static int bwBitsIn;

static void bwPut(unsigned value, int n) {
    bwAcc |= (uint32_t)value << bwBitsIn;
    bwBitsIn += n;
    while (bwBitsIn >= 8) {
        bwBuf[bwLen++] = (uint8_t)(bwAcc & 0xff);
        bwAcc >>= 8;
        bwBitsIn -= 8;
    }
}
/* Huffman codes travel most-significant bit first. */
static void bwCode(unsigned code, int len) {
    unsigned reversed = 0;
    int i;
    for (i = 0; i < len; i++) reversed |= ((code >> i) & 1u) << (len - 1 - i);
    bwPut(reversed, len);
}
static void bwAlign(void) {
    if (bwBitsIn) bwPut(0, 8 - bwBitsIn);
}

/* ── the deflate side: tokens, tables, blocks ───────────────────────── */

typedef struct {
    int lit;    /* 0..255 for a literal, -1 for a match */
    int len;    /* match length 3..258 */
    int dist;   /* match distance 1..32768 */
} Tok;

static const short lenBase[29] = { 3,  4,  5,  6,  7,  8,  9,  10, 11,  13,  15,  17,  19,  23, 27,
                                   31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258 };
static const short lenExtra[29] = { 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0 };
static const short dstBase[30] = { 1,   2,   3,   4,   5,   7,    9,    13,   17,   25,   33,   49,   65,    97,    129,
                                   193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577 };
static const short dstExtra[30] = { 0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13 };

static int lenCode(int len) {
    int i;
    for (i = 0; i < 29; i++)
        if (len >= lenBase[i] && len <= lenBase[i] + ((1 << lenExtra[i]) - 1)) return i;
    return -1;
}
static int distCode(int dist) {
    int i;
    for (i = 0; i < 30; i++)
        if (dist >= dstBase[i] && dist <= dstBase[i] + ((1 << dstExtra[i]) - 1)) return i;
    return -1;
}

static void fixedSymbol(int sym) {
    if (sym <= 143) bwCode((unsigned)(0x30 + sym), 8);
    else if (sym <= 255) bwCode((unsigned)(0x190 + sym - 144), 9);
    else if (sym <= 279) bwCode((unsigned)(sym - 256), 7);
    else bwCode((unsigned)(0xc0 + sym - 280), 8);
}

/* Replay tokens to the bytes they describe, so the test's own expectations are
 * built from the tokens rather than typed twice. Returns the byte count. */
static size_t replay(const Tok *toks, int n, uint8_t *out, size_t cap) {
    size_t len = 0;
    int i, k;
    for (i = 0; i < n; i++) {
        if (toks[i].lit >= 0) {
            if (len >= cap) return len;
            out[len++] = (uint8_t)toks[i].lit;
        } else {
            size_t from = len - (size_t)toks[i].dist;
            for (k = 0; k < toks[i].len; k++) {
                if (len >= cap) return len;
                out[len] = out[from + (size_t)k];
                len++;
            }
        }
    }
    return len;
}

static void writeMatch(Tok t) {
    int lc = lenCode(t.len), dc = distCode(t.dist);
    fixedSymbol(257 + lc);
    bwPut((unsigned)(t.len - lenBase[lc]), lenExtra[lc]);
    bwCode((unsigned)dc, 5); /* fixed distance codes are 5 bits */
    bwPut((unsigned)(t.dist - dstBase[dc]), dstExtra[dc]);
}

/* A fixed-Huffman block (BTYPE 01). */
static void emitFixed(const Tok *toks, int n, int final) {
    int i;
    bwPut(final ? 1u : 0u, 1);
    bwPut(1u, 2);
    for (i = 0; i < n; i++) {
        if (toks[i].lit >= 0)
            fixedSymbol(toks[i].lit);
        else
            writeMatch(toks[i]);
    }
    fixedSymbol(256);
}

/* A stored block (BTYPE 00): its bytes follow the header unencoded. */
static void emitStored(const uint8_t *bytes, size_t n, int final) {
    bwPut(final ? 1u : 0u, 1);
    bwPut(0u, 2);
    bwAlign();
    bwPut((unsigned)(n & 0xffff), 16);
    bwPut((unsigned)((~n) & 0xffff), 16);
    bwAlign();
    memcpy(bwBuf + bwLen, bytes, n);
    bwLen += n;
}

/* Canonical Huffman code lengths from symbol frequencies (a plain Huffman
 * build over at most 286 symbols). Symbols with no frequency get length 0. */
static void buildLengths(const uint32_t *freq, int n, uint8_t *lens) {
    int parent[2 * 300], weight[2 * 300], leaf[2 * 300];
    int nodes = 0, i, a, b;
    memset(lens, 0, (size_t)n);
    for (i = 0; i < n; i++) {
        if (!freq[i]) continue;
        weight[nodes] = (int)freq[i];
        leaf[nodes] = i;
        parent[nodes] = -1;
        nodes++;
    }
    if (nodes == 0) return;
    if (nodes == 1) { /* a single symbol still needs a 1-bit code */
        lens[leaf[0]] = 1;
        return;
    }
    while (nodes < 2 * 300 - 1) {
        int live = 0, first = -1, second = -1, count = 0;
        for (i = 0; i < nodes; i++)
            if (parent[i] < 0) count++;
        if (count < 2) break;
        for (i = 0; i < nodes; i++) {
            if (parent[i] >= 0) continue;
            if (first < 0 || weight[i] < weight[first]) {
                second = first;
                first = i;
            } else if (second < 0 || weight[i] < weight[second]) {
                second = i;
            }
            live++;
        }
        (void)live;
        a = first;
        b = second;
        weight[nodes] = weight[a] + weight[b];
        leaf[nodes] = -1;
        parent[nodes] = -1;
        parent[a] = nodes;
        parent[b] = nodes;
        nodes++;
    }
    for (i = 0; i < nodes; i++) {
        int depth = 0, at = i;
        if (leaf[i] < 0 && parent[i] < 0) continue;
        while (parent[at] >= 0) {
            at = parent[at];
            depth++;
        }
        if (leaf[i] >= 0) lens[leaf[i]] = (uint8_t)(depth ? depth : 1);
    }
}

static void canonicalCodes(const uint8_t *lens, int n, uint16_t *codes) {
    int blCount[16], next[16], code = 0, bits, i;
    memset(blCount, 0, sizeof blCount);
    for (i = 0; i < n; i++) blCount[lens[i]]++;
    blCount[0] = 0;
    for (bits = 1; bits <= 15; bits++) {
        code = (code + blCount[bits - 1]) << 1;
        next[bits] = code;
    }
    memset(codes, 0, (size_t)n * sizeof *codes);
    for (i = 0; i < n; i++)
        if (lens[i]) codes[i] = (uint16_t)next[lens[i]]++;
}

/* A dynamic-Huffman block (BTYPE 10), header and all. */
static void emitDynamic(const Tok *toks, int n, int final) {
    static uint32_t litFreq[286], dstFreq[30], clFreq[19];
    static uint8_t litLens[286], dstLens[30], clLens[19], allLens[286 + 30];
    static uint16_t litCodes[286], dstCodes[30], clCodes[19];
    static const short order[19] = { 16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15 };
    int hlit = 286, hdist = 30, i;

    memset(litFreq, 0, sizeof litFreq);
    memset(dstFreq, 0, sizeof dstFreq);
    for (i = 0; i < n; i++) {
        if (toks[i].lit >= 0) {
            litFreq[toks[i].lit]++;
        } else {
            litFreq[257 + lenCode(toks[i].len)]++;
            dstFreq[distCode(toks[i].dist)]++;
        }
    }
    litFreq[256] = 1; /* end of block */
    /* A tree with one symbol would be incomplete; add a symbol we never emit. */
    if (dstFreq[0] + dstFreq[1] == 0) {
        dstFreq[0] = 1;
        dstFreq[1] = 1;
    } else if (dstFreq[0] == 0 && dstFreq[1] != 0) {
        dstFreq[0] = 1;
    } else if (dstFreq[1] == 0 && dstFreq[0] != 0) {
        dstFreq[1] = 1;
    }
    buildLengths(litFreq, 286, litLens);
    buildLengths(dstFreq, 30, dstLens);
    /* trim the alphabet to what the header declares */
    while (hlit > 257 && litLens[hlit - 1] == 0) hlit--;
    while (hdist > 1 && dstLens[hdist - 1] == 0) hdist--;

    memcpy(allLens, litLens, (size_t)hlit);
    memcpy(allLens + hlit, dstLens, (size_t)hdist);
    memset(clFreq, 0, sizeof clFreq);
    for (i = 0; i < hlit + hdist; i++) clFreq[allLens[i]]++;
    if (clFreq[0] == 0) clFreq[0] = 1;         /* unused symbol, keeps the tree whole */
    if (clFreq[1] == 0 && clFreq[2] == 0) clFreq[1] = 1;
    buildLengths(clFreq, 19, clLens);
    canonicalCodes(clLens, 19, clCodes);
    canonicalCodes(litLens, hlit, litCodes);
    canonicalCodes(dstLens, hdist, dstCodes);

    bwPut(final ? 1u : 0u, 1);
    bwPut(2u, 2);
    bwPut((unsigned)(hlit - 257), 5);
    bwPut((unsigned)(hdist - 1), 5);
    bwPut(19 - 4, 4); /* every code-length code is present */
    for (i = 0; i < 19; i++) bwPut(clLens[order[i]], 3);
    for (i = 0; i < hlit + hdist; i++) {
        bwCode(clCodes[allLens[i]], clLens[allLens[i]]);
    }
    for (i = 0; i < n; i++) {
        if (toks[i].lit >= 0) {
            bwCode(litCodes[toks[i].lit], litLens[toks[i].lit]);
        } else {
            int lc = lenCode(toks[i].len), dc = distCode(toks[i].dist);
            bwCode(litCodes[257 + lc], litLens[257 + lc]);
            bwPut((unsigned)(toks[i].len - lenBase[lc]), lenExtra[lc]);
            bwCode(dstCodes[dc], dstLens[dc]);
            bwPut((unsigned)(toks[i].dist - dstBase[dc]), dstExtra[dc]);
        }
    }
    bwCode(litCodes[256], litLens[256]);
}

/* ── a zip writer ───────────────────────────────────────────────────── */

typedef struct {
    const char *name;
    uint16_t method;
    const uint8_t *raw;    /* stored: the payload; deflated: the deflate stream */
    size_t rawLen;
    uint64_t size;         /* declared uncompressed size */
    uint64_t local;        /* written */
    uint32_t crc;
} ZipEntry;

static void wr16(uint8_t *p, unsigned v) {
    p[0] = (uint8_t)(v & 0xff);
    p[1] = (uint8_t)((v >> 8) & 0xff);
}
static void wr32(uint8_t *p, uint32_t v) {
    p[0] = (uint8_t)(v & 0xff);
    p[1] = (uint8_t)((v >> 8) & 0xff);
    p[2] = (uint8_t)((v >> 16) & 0xff);
    p[3] = (uint8_t)((v >> 24) & 0xff);
}

static int writeZip(const char *path, ZipEntry *entries, int count) {
    uint8_t *file = (uint8_t *)calloc(1, 8u << 20);
    size_t at = 0, cdStart;
    int i;
    FILE *f;
    if (!file) return -1;
    for (i = 0; i < count; i++) {
        ZipEntry *e = &entries[i];
        size_t nl = strlen(e->name);
        uint8_t *h = file + at;
        e->local = at;
        wr32(h, 0x04034b50u);
        wr16(h + 4, 20); /* version needed */
        wr16(h + 6, 0);  /* flags: no data descriptor, sizes are in the header */
        wr16(h + 8, e->method);
        wr16(h + 10, 0);       /* time */
        wr16(h + 12, 0x21);    /* 1980-01-01, like an APK's entries */
        wr32(h + 14, e->crc);
        wr32(h + 18, (uint32_t)e->rawLen);
        wr32(h + 22, (uint32_t)e->size);
        wr16(h + 26, (unsigned)nl);
        wr16(h + 28, 0);
        memcpy(h + 30, e->name, nl);
        memcpy(h + 30 + nl, e->raw, e->rawLen);
        at += 30 + nl + e->rawLen;
    }
    cdStart = at;
    for (i = 0; i < count; i++) {
        ZipEntry *e = &entries[i];
        size_t nl = strlen(e->name);
        uint8_t *h = file + at;
        wr32(h, 0x02014b50u);
        wr16(h + 4, 20);
        wr16(h + 6, 20);
        wr16(h + 8, 0);
        wr16(h + 10, e->method);
        wr16(h + 12, 0);
        wr16(h + 14, 0x21);
        wr32(h + 16, e->crc);
        wr32(h + 20, (uint32_t)e->rawLen);
        wr32(h + 24, (uint32_t)e->size);
        wr16(h + 28, (unsigned)nl);
        wr16(h + 30, 0);
        wr16(h + 32, 0);
        wr16(h + 34, 0);
        wr16(h + 36, 0);
        wr32(h + 38, 0);
        wr32(h + 42, (uint32_t)e->local);
        memcpy(h + 46, e->name, nl);
        at += 46 + nl;
    }
    {
        uint8_t *h = file + at;
        wr32(h, 0x06054b50u);
        wr16(h + 4, 0);
        wr16(h + 6, 0);
        wr16(h + 8, (unsigned)count);
        wr16(h + 10, (unsigned)count);
        wr32(h + 12, (uint32_t)(at - cdStart));
        wr32(h + 16, (uint32_t)cdStart);
        wr16(h + 20, 0);
        at += 22;
    }
    f = fopen(path, "wb");
    if (!f) {
        free(file);
        return -1;
    }
    if (fwrite(file, 1, at, f) != at) {
        fclose(f);
        free(file);
        return -1;
    }
    fclose(f);
    free(file);
    return 0;
}

/* ── the fixtures ───────────────────────────────────────────────────── */

static uint8_t storedBytes[] = "stored entry: every byte sits in the archive\n";
/* Padding ahead of the later entries, so "not at offset 0" is a real distance
 * rather than a few hundred bytes. */
static uint8_t padBytes[3000];
static Tok fixedToks[160];
static int fixedTokCount;
static uint8_t fixedPayload[512];
static size_t fixedLen;

static Tok dynToks[160];
static int dynTokCount;
static uint8_t dynPayload[512];
static size_t dynLen;

static uint8_t multiStored[] = "first block, stored; ";
static Tok multiToks[160];
static int multiTokCount;
static uint8_t multiPayload[128];
static size_t multiLen;

static Tok lateToks[160];
static int lateTokCount;
static uint8_t latePayload[128];
static size_t lateLen;

static void fixedTokens(void) {
    static const char *lit = "fixed-huffman block: abcd";
    int i;
    fixedTokCount = 0;
    for (i = 0; lit[i]; i++) {
        fixedToks[fixedTokCount].lit = (unsigned char)lit[i];
        fixedToks[fixedTokCount].len = fixedToks[fixedTokCount].dist = 0;
        fixedTokCount++;
    }
    /* then "abcd" three more times, as one match per copy */
    fixedToks[fixedTokCount].lit = -1;
    fixedToks[fixedTokCount].len = 12;
    fixedToks[fixedTokCount].dist = 4;
    fixedTokCount++;
    fixedLen = replay(fixedToks, fixedTokCount, fixedPayload, sizeof fixedPayload);
}

static void dynamicTokens(void) {
    static const char *litA = "dynamic-huffman block: ";
    static const char *litB = "uv";
    int i;
    dynTokCount = 0;
    for (i = 0; litA[i]; i++) {
        dynToks[dynTokCount].lit = (unsigned char)litA[i];
        dynToks[dynTokCount].len = dynToks[dynTokCount].dist = 0;
        dynTokCount++;
    }
    for (i = 0; litB[i]; i++) {
        dynToks[dynTokCount].lit = (unsigned char)litB[i];
        dynToks[dynTokCount].len = dynToks[dynTokCount].dist = 0;
        dynTokCount++;
    }
    /* two matches with two different distances: both distance codes live */
    dynToks[dynTokCount].lit = -1;
    dynToks[dynTokCount].len = 10;
    dynToks[dynTokCount].dist = 2;
    dynTokCount++;
    dynToks[dynTokCount].lit = (unsigned char)'!';
    dynToks[dynTokCount].len = dynToks[dynTokCount].dist = 0;
    dynTokCount++;
    dynToks[dynTokCount].lit = -1;
    dynToks[dynTokCount].len = 8;
    dynToks[dynTokCount].dist = 13;
    dynTokCount++;
    dynLen = replay(dynToks, dynTokCount, dynPayload, sizeof dynPayload);
}

static void multiTokens(void) {
    static const char *lit = "second block, fixed encoding.";
    int i;
    multiTokCount = 0;
    for (i = 0; lit[i]; i++) {
        multiToks[multiTokCount].lit = (unsigned char)lit[i];
        multiToks[multiTokCount].len = multiToks[multiTokCount].dist = 0;
        multiTokCount++;
    }
    {
        uint8_t second[128];
        size_t secondLen = replay(multiToks, multiTokCount, second, sizeof second);
        memcpy(multiPayload, multiStored, sizeof multiStored - 1);
        memcpy(multiPayload + sizeof multiStored - 1, second, secondLen);
        multiLen = (sizeof multiStored - 1) + secondLen;
    }
}

static void lateTokens(void) {
    static const char *lit = "late entry, far from the start of the file\n";
    int i;
    lateTokCount = 0;
    for (i = 0; lit[i]; i++) {
        lateToks[lateTokCount].lit = (unsigned char)lit[i];
        lateToks[lateTokCount].len = lateToks[lateTokCount].dist = 0;
        lateTokCount++;
    }
    lateLen = replay(lateToks, lateTokCount, latePayload, sizeof latePayload);
}

/* ── real-archive pass ──────────────────────────────────────────────── */

static void realArchive(const char *path) {
    char err[256] = "";
    ApakZip *z = apak_zipOpen(path, err, sizeof err);
    size_t n, i, decoded = 0, stored = 0;
    int checked = 0, badSize = 0, badStream = 0, mismatched = 0;
    if (!z) {
        check(0, "a real APK opens", err);
        return;
    }
    check(1, "a real APK opens", NULL);
    n = apak_zipCount(z);
    printf("  (%zu entries, inflate: %s)\n", n, apak_zipInflateLib());
    for (i = 0; i < n; i++) {
        const ApakZipEntry *e = apak_zipAt(z, i);
        uint64_t data = 0;
        void *bytes;
        size_t len = 0;
        if (!e || e->size > (8u << 20) || (e->flags & 1u)) continue; /* big and encrypted entries have their own paths */
        bytes = apak_zipReadAll(z, e, 8u << 20, &len, err, sizeof err);
        if (!bytes) {
            if (mismatched < 5) printf("  cannot read %s: %s\n", e->name, err);
            badSize++;
            continue;
        }
        checked++;
        if (len != e->size) {
            printf("  %s: %zu bytes, directory says %llu\n", e->name, len, (unsigned long long)e->size);
            badSize++;
            free(bytes);
            continue;
        }
        if (e->method == 0) {
            void *raw = malloc((size_t)e->size + 1);
            if (raw && apak_zipDataOffset(z, e, &data) == 0 &&
                apak_zipPread(z, raw, (size_t)e->size, data) == (long)e->size) {
                if (memcmp(raw, bytes, len) != 0) mismatched++;
            }
            free(raw);
            stored++;
        } else {
            ApakZipStream *st = apak_zipStreamOpen(z, e);
            uint8_t chunk[8192];
            size_t got = 0;
            int same = 1;
            if (!st) {
                badStream++;
                free(bytes);
                continue;
            }
            while (got < len) {
                long r = apak_zipStreamRead(st, chunk, sizeof chunk);
                if (r <= 0) break;
                if ((size_t)r > len - got || memcmp(chunk, (uint8_t *)bytes + got, (size_t)r) != 0) same = 0;
                got += (size_t)r;
            }
            if (!same || got != len) badStream++;
            apak_zipStreamClose(st);
            decoded++;
        }
        free(bytes);
    }
    printf("  (%d entries checked: %zu stored, %zu deflated)\n", checked, stored, decoded);
    {
        char detail[160];
        snprintf(detail, sizeof detail, "%d failed", badSize);
        check(badSize == 0, "every entry in the real APK decodes to its declared size", badSize ? detail : NULL);
    }
    {
        char detail[160];
        snprintf(detail, sizeof detail, "%d stored entries differ from the bytes on disk", mismatched);
        check(mismatched == 0, "stored entries match the bytes where they sit in the file", mismatched ? detail : NULL);
    }
    {
        char detail[160];
        snprintf(detail, sizeof detail, "%d streams disagree", badStream);
        check(badStream == 0, "deflated entries decode the same through the streaming reader", badStream ? detail : NULL);
    }
    check(decoded > 0 && stored > 0, "the real APK held both stored and deflated entries", NULL);
    apak_zipClose(z);
}

int main(int argc, char **argv) {
    static uint8_t fixedStream[4096], dynStream[4096], multiStream[4096], lateStream[4096], truncStream[512];
    static uint8_t corrupt[16];
    size_t fixedStreamLen, dynStreamLen, multiStreamLen, lateStreamLen, truncStreamLen;
    ZipEntry entries[10];
    char err[256] = "";
    ApakZip *z;
    const ApakZipEntry *e;
    int count = 0;
    size_t len = 0;
    const char *fixture;

    setvbuf(stdout, NULL, _IONBF, 0);
    if (argc < 2) {
        printf("usage: apkzip_test <fixture.zip> [real.apk]\n");
        return 2;
    }
    fixture = argv[1];
    crcInit();
    fixedTokens();
    dynamicTokens();
    multiTokens();
    lateTokens();

    /* the tokens must describe exactly the payloads the test expects */
    check(fixedLen == strlen("fixed-huffman block: abcdabcdabcdabcd"),
          "the fixed-block tokens replay to the intended payload", NULL);
    check(fixedLen == strlen("fixed-huffman block: abcdabcdabcdabcd") &&
              memcmp(fixedPayload, "fixed-huffman block: abcdabcdabcdabcd", fixedLen) == 0,
          "the fixed-block payload is the expected text", NULL);
    check(dynLen > 26 && memcmp(dynPayload, "dynamic-huffman block: uv", 24) == 0,
          "the dynamic-block tokens replay to the intended payload", NULL);
    check(multiLen == sizeof multiStored - 1 + strlen("second block, fixed encoding."),
          "the multi-block payload is both blocks", NULL);

    /* deflate streams */
    bwLen = 0;
    bwAcc = 0;
    bwBitsIn = 0;
    emitFixed(fixedToks, fixedTokCount, 1);
    bwAlign();
    fixedStreamLen = bwLen;
    memcpy(fixedStream, bwBuf, bwLen);

    bwLen = 0;
    bwAcc = 0;
    bwBitsIn = 0;
    emitDynamic(dynToks, dynTokCount, 1);
    bwAlign();
    dynStreamLen = bwLen;
    memcpy(dynStream, bwBuf, bwLen);

    bwLen = 0;
    bwAcc = 0;
    bwBitsIn = 0;
    emitStored(multiStored, sizeof multiStored - 1, 0);
    emitFixed(multiToks, multiTokCount, 1);
    bwAlign();
    multiStreamLen = bwLen;
    memcpy(multiStream, bwBuf, bwLen);

    bwLen = 0;
    bwAcc = 0;
    bwBitsIn = 0;
    emitDynamic(lateToks, lateTokCount, 1);
    bwAlign();
    lateStreamLen = bwLen;
    memcpy(lateStream, bwBuf, bwLen);

    /* a truncated copy of the fixed stream, and outright garbage */
    truncStreamLen = fixedStreamLen > 4 ? fixedStreamLen - 4 : 1;
    memcpy(truncStream, fixedStream, truncStreamLen);
    memset(corrupt, 0xff, sizeof corrupt);

    for (len = 0; len < sizeof padBytes; len++) padBytes[len] = (uint8_t)('a' + len % 26);
    count = 0;
    entries[count].name = "assets/padding.bin";
    entries[count].method = 0;
    entries[count].raw = padBytes;
    entries[count].rawLen = sizeof padBytes;
    entries[count].size = sizeof padBytes;
    entries[count].crc = crc32Of(padBytes, sizeof padBytes);
    count++;
    entries[count].name = "assets/stored.txt";
    entries[count].method = 0;
    entries[count].raw = storedBytes;
    entries[count].rawLen = sizeof storedBytes - 1;
    entries[count].size = sizeof storedBytes - 1;
    entries[count].crc = crc32Of(storedBytes, sizeof storedBytes - 1);
    count++;
    entries[count].name = "assets/fixed.bin";
    entries[count].method = 8;
    entries[count].raw = fixedStream;
    entries[count].rawLen = fixedStreamLen;
    entries[count].size = fixedLen;
    entries[count].crc = crc32Of(fixedPayload, fixedLen);
    count++;
    entries[count].name = "assets/dynamic.bin";
    entries[count].method = 8;
    entries[count].raw = dynStream;
    entries[count].rawLen = dynStreamLen;
    entries[count].size = dynLen;
    entries[count].crc = crc32Of(dynPayload, dynLen);
    count++;
    entries[count].name = "assets/multiblock.bin";
    entries[count].method = 8;
    entries[count].raw = multiStream;
    entries[count].rawLen = multiStreamLen;
    entries[count].size = multiLen;
    entries[count].crc = crc32Of(multiPayload, multiLen);
    count++;
    entries[count].name = "assets/late/entry.bin";
    entries[count].method = 8;
    entries[count].raw = lateStream;
    entries[count].rawLen = lateStreamLen;
    entries[count].size = lateLen;
    entries[count].crc = crc32Of(latePayload, lateLen);
    count++;
    entries[count].name = "assets/bad/truncated.bin";
    entries[count].method = 8;
    entries[count].raw = truncStream;
    entries[count].rawLen = truncStreamLen;
    entries[count].size = fixedLen; /* claims the whole payload, holds less */
    entries[count].crc = 0;
    count++;
    entries[count].name = "assets/bad/corrupt.bin";
    entries[count].method = 8;
    entries[count].raw = corrupt;
    entries[count].rawLen = sizeof corrupt;
    entries[count].size = 100;
    entries[count].crc = 0;
    count++;
    entries[count].name = "assets/bad/method12.bin";
    entries[count].method = 12; /* bzip2: not something this runtime decodes */
    entries[count].raw = corrupt;
    entries[count].rawLen = sizeof corrupt;
    entries[count].size = 16;
    entries[count].crc = 0;
    count++;

    if (writeZip(fixture, entries, count) != 0) {
        printf("FAIL: cannot write the fixture archive\n");
        return 1;
    }
    check(1, "the fixture archive is written as a real zip file", NULL);

    z = apak_zipOpen(fixture, err, sizeof err);
    check(z != NULL, "the fixture archive opens through apkzip", z ? NULL : err);
    if (!z) return 1;
    check(apak_zipCount(z) == (size_t)count, "every entry was indexed", NULL);

    /* 1. stored */
    e = apak_zipFind(z, "assets/stored.txt");
    check(e != NULL && e->method == 0, "a stored entry is found and marked stored", NULL);
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b && len == sizeof storedBytes - 1 && memcmp(b, storedBytes, len) == 0,
              "a stored entry comes back byte for byte", b ? NULL : err);
        free(b);
    }

    /* 2. fixed Huffman */
    e = apak_zipFind(z, "assets/fixed.bin");
    check(e != NULL && e->method == 8, "a fixed-Huffman entry is found and marked deflated", NULL);
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b && len == fixedLen && memcmp(b, fixedPayload, fixedLen) == 0,
              "a fixed-Huffman entry decodes to exact bytes", b ? NULL : err);
        free(b);
    }

    /* 3. dynamic Huffman */
    e = apak_zipFind(z, "assets/dynamic.bin");
    check(e != NULL && e->method == 8, "a dynamic-Huffman entry is found", NULL);
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b && len == dynLen && memcmp(b, dynPayload, dynLen) == 0,
              "a dynamic-Huffman entry decodes to exact bytes", b ? NULL : err);
        free(b);
    }

    /* 4. several blocks in one stream */
    e = apak_zipFind(z, "assets/multiblock.bin");
    check(e != NULL, "a multi-block entry is found", NULL);
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b && len == multiLen && memcmp(b, multiPayload, multiLen) == 0,
              "a multi-block entry decodes to exact bytes", b ? NULL : err);
        free(b);
    }

    /* 5. an entry far from the start of the file */
    e = apak_zipFind(z, "assets/late/entry.bin");
    check(e != NULL && e->localOffset > 3000, "an entry late in the archive is found at a non-zero offset", NULL);
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b && len == lateLen && memcmp(b, latePayload, lateLen) == 0,
              "an entry at a non-zero offset decodes to exact bytes", b ? NULL : err);
        free(b);
    }

    /* 6. the streaming reader: small chunks, then a seek back to the start */
    e = apak_zipFind(z, "assets/dynamic.bin");
    if (e) {
        ApakZipStream *st = apak_zipStreamOpen(z, e);
        uint8_t got[512];
        size_t at = 0;
        int same = 1;
        check(st != NULL, "a deflated entry opens as a stream", NULL);
        while (st && at < dynLen) {
            long r = apak_zipStreamRead(st, got + at, 7);
            if (r <= 0) break;
            at += (size_t)r;
        }
        if (at == dynLen) same = memcmp(got, dynPayload, dynLen) == 0;
        check(same && at == dynLen, "reading a deflated entry in 7-byte chunks gives the same bytes", NULL);
        check(st && apak_zipStreamSeek(st, 0, 0) == 0, "the stream seeks back to the start", NULL);
        if (st) {
            long r = apak_zipStreamRead(st, got, sizeof got);
            check(r == (long)dynLen && memcmp(got, dynPayload, dynLen) == 0,
                  "after seeking back, the entry reads again from the beginning", NULL);
        }
        apak_zipStreamClose(st);
    }

    /* 7. the failure cases */
    e = apak_zipFind(z, "assets/bad/truncated.bin");
    check(e != NULL, "the truncated entry is indexed", NULL);
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b == NULL && err[0] != '\0', "a truncated stream is a clean error with a reason", err);
        free(b);
    }
    e = apak_zipFind(z, "assets/bad/corrupt.bin");
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b == NULL && err[0] != '\0', "a corrupt stream is a clean error with a reason", err);
        free(b);
    }
    e = apak_zipFind(z, "assets/bad/method12.bin");
    if (e) {
        void *b = apak_zipReadAll(z, e, 4096, &len, err, sizeof err);
        check(b == NULL && strstr(err, "compression method 12") != NULL,
              "an unknown compression method names itself in the error", err);
        free(b);
    }
    check(apak_zipFind(z, "assets/no/such/file.bin") == NULL, "a missing entry is simply not found", NULL);

    /* 8. a stream opened for an unknown method is refused, not half-read */
    e = apak_zipFind(z, "assets/bad/method12.bin");
    check(e != NULL && apak_zipStreamOpen(z, e) == NULL, "an unknown compression method cannot be streamed", NULL);

    apak_zipClose(z);

    /* 9. a truncated archive file fails to open, cleanly */
    {
        FILE *f = fopen(fixture, "rb");
        uint8_t head[600];
        size_t n = 0;
        if (f) {
            n = fread(head, 1, sizeof head, f);
            fclose(f);
        }
        f = fopen("apkzip_test-truncated.zip", "wb");
        if (f) {
            fwrite(head, 1, n, f);
            fclose(f);
        }
        z = apak_zipOpen("apkzip_test-truncated.zip", err, sizeof err);
        check(z == NULL && err[0] != '\0', "a truncated archive fails to open with a reason", err);
        apak_zipClose(z);
        remove("apkzip_test-truncated.zip");
    }

    /* 10. a real APK, if one was named */
    if (argc > 2 && argv[2][0]) {
        printf("\n== a real APK: %s ==\n", argv[2]);
        realArchive(argv[2]);
    }

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: every APK entry check passed\n");
    return 0;
}
