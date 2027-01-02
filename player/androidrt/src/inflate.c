/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* inflate.c — see inflate.h.
 *
 * A direct implementation of RFC 1951 in the shape puff.c (zlib's reference
 * decoder) uses: canonical Huffman codes decoded bit by bit from a count/
 * symbol table, blocks and stored runs handled as a small state machine, and
 * a 32 KiB ring for the history a match refers back to. The only addition is
 * that output is pulled in whatever sizes the caller wants, so a 100 MB entry
 * costs a window and a pending-symbol buffer rather than a second copy.
 *
 * Bits arrive least-significant first inside each byte; Huffman codes are
 * packed most-significant bit first, which is why decode() starts at the low
 * end of the accumulated word and shifts left each round.
 */
#include "inflate.h"

#include "bioniccompat.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define MAXBITS 15
#define MAXLCODES 286
#define MAXDCODES 30
#define MAXCODES (MAXLCODES + MAXDCODES)
#define FIXLCODES 288
#define WINDOW 32768
#define MAXMATCH 258

typedef struct {
    short count[MAXBITS + 1];  /* how many codes of each length */
    short symbol[FIXLCODES];   /* symbols ordered by code length, then value */
} Huff;

struct ApakInflate {
    const uint8_t *in;
    size_t inLen;
    size_t inPos;
    uint32_t bitBuf;
    int bitCnt;

    uint64_t declared;
    uint64_t produced;

    uint8_t win[WINDOW];
    unsigned winPos;

    int started;      /* a block header has been read */
    int blockFinal;   /* BFINAL of the current block */
    int blockType;    /* 0 stored, 1 fixed, 2 dynamic */
    uint32_t storedLeft;
    int haveTables;

    Huff lit;
    Huff dist;

    /* one decoded symbol's output (1..258 bytes) waiting for the caller */
    uint8_t pend[MAXMATCH];
    int pendLen;
    int pendPos;

    int done;
    int failed;
    int stream;     /* zlib streaming mode: input may run dry, output size unknown */
    int needInput;  /* the last read stopped because the input buffer was empty */
    char err[200];
};

typedef struct {
    size_t inPos;
    uint32_t bitBuf;
    int bitCnt;
    int started, blockFinal, blockType, haveTables, done, failed;
    uint32_t storedLeft;
    int pendLen, pendPos;
    uint64_t produced;
    unsigned winPos;
} InflateSnap;

static InflateSnap snapTake(const ApakInflate *inf) {
    InflateSnap s;
    s.inPos = inf->inPos;
    s.bitBuf = inf->bitBuf;
    s.bitCnt = inf->bitCnt;
    s.started = inf->started;
    s.blockFinal = inf->blockFinal;
    s.blockType = inf->blockType;
    s.haveTables = inf->haveTables;
    s.done = inf->done;
    s.failed = inf->failed;
    s.storedLeft = inf->storedLeft;
    s.pendLen = inf->pendLen;
    s.pendPos = inf->pendPos;
    s.produced = inf->produced;
    s.winPos = inf->winPos;
    return s;
}

static void snapRestore(ApakInflate *inf, const InflateSnap *s) {
    inf->inPos = s->inPos;
    inf->bitBuf = s->bitBuf;
    inf->bitCnt = s->bitCnt;
    inf->started = s->started;
    inf->blockFinal = s->blockFinal;
    inf->blockType = s->blockType;
    inf->haveTables = s->haveTables;
    inf->done = s->done;
    inf->failed = s->failed;
    inf->storedLeft = s->storedLeft;
    inf->pendLen = s->pendLen;
    inf->pendPos = s->pendPos;
    inf->produced = s->produced;
    inf->winPos = s->winPos;
}

static const short lengthBase[29] = { 3,  4,  5,  6,  7,  8,  9,  10, 11,  13,  15,  17,  19,  23, 27,
                                      31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258 };
static const short lengthExtra[29] = { 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 0 };
static const short distBase[30] = { 1,   2,   3,   4,   5,   7,    9,    13,   17,   25,   33,   49,   65,    97,    129,
                                    193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577 };
static const short distExtra[30] = { 0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13 };
static const short codeOrder[19] = { 16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15 };

static int fail(ApakInflate *inf, const char *why) {
    if (!inf->failed) snprintf(inf->err, sizeof inf->err, "%s", why);
    inf->failed = 1;
    return -1;
}

/* ── bits ───────────────────────────────────────────────────────────── */

static int needBits(ApakInflate *inf, int n) {
    while (inf->bitCnt < n) {
        if (inf->inPos >= inf->inLen) return 0;
        inf->bitBuf |= (uint32_t)inf->in[inf->inPos++] << inf->bitCnt;
        inf->bitCnt += 8;
    }
    return 1;
}

static int getBits(ApakInflate *inf, int n) {
    int v;
    if (n == 0) return 0;
    if (!needBits(inf, n)) return -1;
    v = (int)(inf->bitBuf & ((1u << n) - 1));
    inf->bitBuf >>= n;
    inf->bitCnt -= n;
    return v;
}

static void alignByte(ApakInflate *inf) {
    int drop = inf->bitCnt & 7;
    inf->bitBuf >>= drop;
    inf->bitCnt -= drop;
}

/* ── Huffman codes ──────────────────────────────────────────────────── */

/* Build the count/symbol table for the given code lengths. Returns 0 when the
 * code is usable, -1 when it is over-subscribed (which no real encoder
 * produces and a corrupt one easily does). A code with one symbol of length 1
 * — the shape RFC 1951 allows for an unused distance tree — is accepted. */
static int huffBuild(Huff *h, const uint8_t *lengths, int n) {
    short offs[MAXBITS + 1];
    int len, sym, left, used = 0;
    for (len = 0; len <= MAXBITS; len++) h->count[len] = 0;
    for (sym = 0; sym < n; sym++) {
        h->count[lengths[sym]]++;
        if (lengths[sym]) used++;
    }
    if (used == 0) return 0; /* no codes at all: a distance tree that is never used */
    left = 1;
    for (len = 1; len <= MAXBITS; len++) {
        left <<= 1;
        left -= h->count[len];
        if (left < 0) return -1;
    }
    offs[1] = 0;
    for (len = 1; len < MAXBITS; len++) offs[len + 1] = (short)(offs[len] + h->count[len]);
    for (sym = 0; sym < n; sym++)
        if (lengths[sym]) h->symbol[offs[lengths[sym]]++] = (short)sym;
    return 0;
}

/* Decode one symbol; -1 on truncation, -2 on a code no length matches. */
static int huffDecode(ApakInflate *inf, const Huff *h) {
    int code = 0, first = 0, index = 0, len;
    for (len = 1; len <= MAXBITS; len++) {
        int bit = getBits(inf, 1);
        if (bit < 0) return -1;
        code |= bit;
        {
            int count = h->count[len];
            if (code - count < first) return h->symbol[index + (code - first)];
            index += count;
            first = (first + count) << 1;
            code <<= 1;
        }
    }
    return -2;
}

static int fixedTables(ApakInflate *inf) {
    uint8_t lengths[FIXLCODES];
    int sym;
    for (sym = 0; sym < 144; sym++) lengths[sym] = 8;
    for (; sym < 256; sym++) lengths[sym] = 9;
    for (; sym < 280; sym++) lengths[sym] = 7;
    for (; sym < FIXLCODES; sym++) lengths[sym] = 8;
    if (huffBuild(&inf->lit, lengths, FIXLCODES) != 0) return fail(inf, "invalid fixed literal table");
    for (sym = 0; sym < MAXDCODES; sym++) lengths[sym] = 5;
    if (huffBuild(&inf->dist, lengths, MAXDCODES) != 0) return fail(inf, "invalid fixed distance table");
    inf->haveTables = 1;
    return 0;
}

static int dynamicTables(ApakInflate *inf) {
    uint8_t lengths[MAXCODES];
    uint8_t codeLens[19];
    Huff codes;
    int hlit, hdist, hclen, i, n;

    hlit = getBits(inf, 5);
    hdist = getBits(inf, 5);
    hclen = getBits(inf, 4);
    if (hlit < 0 || hdist < 0 || hclen < 0) {
        if (inf->stream) return 2;
        return fail(inf, "truncated dynamic block header");
    }
    hlit += 257;
    hdist += 1;
    hclen += 4;
    if (hlit > MAXLCODES || hdist > MAXDCODES) return fail(inf, "dynamic block declares too many symbols");

    memset(codeLens, 0, sizeof codeLens);
    for (i = 0; i < hclen; i++) {
        int v = getBits(inf, 3);
        if (v < 0) {
            if (inf->stream) return 2;
            return fail(inf, "truncated code-length table");
        }
        codeLens[codeOrder[i]] = (uint8_t)v;
    }
    if (huffBuild(&codes, codeLens, 19) != 0) return fail(inf, "over-subscribed code-length table");

    memset(lengths, 0, sizeof lengths);
    n = 0;
    while (n < hlit + hdist) {
        int sym = huffDecode(inf, &codes), repeat = 0, value = 0;
        if (sym == -1 && inf->stream) return 2;
        if (sym < 0) return fail(inf, sym == -1 ? "truncated code lengths" : "invalid code-length symbol");
        if (sym < 16) {
            lengths[n++] = (uint8_t)sym;
            continue;
        }
        if (sym == 16) {
            int extra = getBits(inf, 2);
            if (extra < 0) {
                if (inf->stream) return 2;
                return fail(inf, "truncated repeat code");
            }
            if (n == 0) return fail(inf, "repeat code with no previous length");
            value = lengths[n - 1];
            repeat = 3 + extra;
        } else if (sym == 17) {
            int extra = getBits(inf, 3);
            if (extra < 0) {
                if (inf->stream) return 2;
                return fail(inf, "truncated repeat code");
            }
            repeat = 3 + extra;
        } else if (sym == 18) {
            int extra = getBits(inf, 7);
            if (extra < 0) {
                if (inf->stream) return 2;
                return fail(inf, "truncated repeat code");
            }
            repeat = 11 + extra;
        } else {
            return fail(inf, "invalid code-length symbol");
        }
        if (n + repeat > hlit + hdist) return fail(inf, "code lengths run past the block header");
        while (repeat--) lengths[n++] = (uint8_t)value;
    }
    if (lengths[256] == 0) return fail(inf, "no end-of-block code");
    if (huffBuild(&inf->lit, lengths, hlit) != 0) return fail(inf, "over-subscribed literal table");
    if (huffBuild(&inf->dist, lengths + hlit, hdist) != 0) return fail(inf, "over-subscribed distance table");
    inf->haveTables = 1;
    return 0;
}

/* ── decoding ───────────────────────────────────────────────────────── */

static void emitByte(ApakInflate *inf, uint8_t b) {
    inf->win[inf->winPos] = b;
    inf->winPos = (inf->winPos + 1) & (WINDOW - 1);
    inf->produced++;
}

/* Fill pend with at least one byte of output, or report the end of the
 * stream. 1 for data, 0 for done, -1 for an error, 2 for need more input
 * (streaming mode). */
static int fillPend(ApakInflate *inf) {
    if (inf->pendPos < inf->pendLen) return 1;
    inf->pendPos = inf->pendLen = 0;
    for (;;) {
        if (inf->failed) return -1;
        if (inf->done) return 0;

        if (!inf->started) {
            InflateSnap snap = snapTake(inf);
            if (!needBits(inf, 3)) {
                if (inf->stream) {
                    snapRestore(inf, &snap);
                    inf->needInput = 1;
                    return 2;
                }
                return fail(inf, "stream ends before the first block");
            }
            inf->blockFinal = getBits(inf, 1);
            inf->blockType = getBits(inf, 2);
            if (inf->blockType == 0) {
                uint32_t len, nlen;
                alignByte(inf);
                if (!needBits(inf, 16)) {
                    if (inf->stream) {
                        snapRestore(inf, &snap);
                        inf->needInput = 1;
                        return 2;
                    }
                    return fail(inf, "truncated stored block header");
                }
                len = (uint32_t)getBits(inf, 16);
                if (!needBits(inf, 16)) {
                    if (inf->stream) {
                        snapRestore(inf, &snap);
                        inf->needInput = 1;
                        return 2;
                    }
                    return fail(inf, "truncated stored block header");
                }
                nlen = (uint32_t)getBits(inf, 16);
                if (len == 0xffffffffu || nlen == 0xffffffffu) return fail(inf, "truncated stored block header");
                if ((len ^ 0xffffu) != nlen) return fail(inf, "stored block length does not match its complement");
                inf->storedLeft = len;
            } else if (inf->blockType == 1) {
                if (fixedTables(inf) != 0) return -1;
            } else if (inf->blockType == 2) {
                int r = dynamicTables(inf);
                if (r == 2) {
                    snapRestore(inf, &snap);
                    inf->needInput = 1;
                    return 2;
                }
                if (r != 0) return -1;
            } else {
                return fail(inf, "invalid block type 3");
            }
            inf->started = 1;
            if (inf->blockType == 0 && inf->storedLeft == 0) {
                inf->started = 0;
                if (inf->blockFinal) inf->done = 1;
                continue;
            }
        }

        if (inf->blockType == 0) {
            uint32_t want = inf->storedLeft < (uint32_t)MAXMATCH ? inf->storedLeft : (uint32_t)MAXMATCH;
            uint32_t take = 0, i;
            alignByte(inf);
            for (i = 0; i < want; i++) {
                int b = getBits(inf, 8);
                if (b < 0) break;
                inf->pend[i] = (uint8_t)b;
                emitByte(inf, (uint8_t)b);
                take++;
            }
            if (take == 0) {
                if (inf->stream) {
                    inf->needInput = 1;
                    return 2;
                }
                return fail(inf, "stream ends inside a stored block");
            }
            inf->storedLeft -= take;
            inf->pendLen = (int)take;
            inf->pendPos = 0;
            if (inf->storedLeft == 0) {
                inf->started = 0;
                if (inf->blockFinal) inf->done = 1;
            }
            if (!inf->stream && inf->produced > inf->declared)
                return fail(inf, "stream holds more data than the directory says");
            return 1;
        }

        {
            InflateSnap snap = snapTake(inf);
            int sym = huffDecode(inf, &inf->lit);
            if (sym == -1) {
                if (inf->stream) {
                    snapRestore(inf, &snap);
                    inf->needInput = 1;
                    return 2;
                }
                return fail(inf, "stream ends inside a literal");
            }
            if (sym == -2) return fail(inf, "invalid literal/length code");
            if (sym < 256) {
                inf->pend[0] = (uint8_t)sym;
                emitByte(inf, (uint8_t)sym);
                inf->pendLen = 1;
                inf->pendPos = 0;
                if (!inf->stream && inf->produced > inf->declared)
                    return fail(inf, "stream holds more data than the directory says");
                return 1;
            }
            if (sym == 256) {
                inf->started = 0;
                inf->haveTables = 0;
                if (inf->blockFinal) inf->done = 1;
                continue;
            }
            sym -= 257;
            if (sym >= 29) return fail(inf, "invalid length code");
            {
                int extra = getBits(inf, lengthExtra[sym]);
                int dsym, dextra;
                unsigned dist, len, i;
                if (extra < 0) {
                    if (inf->stream) {
                        snapRestore(inf, &snap);
                        inf->needInput = 1;
                        return 2;
                    }
                    return fail(inf, "stream ends inside a length");
                }
                len = (unsigned)lengthBase[sym] + (unsigned)extra;
                dsym = huffDecode(inf, &inf->dist);
                if (dsym == -1) {
                    if (inf->stream) {
                        snapRestore(inf, &snap);
                        inf->needInput = 1;
                        return 2;
                    }
                    return fail(inf, "stream ends inside a distance");
                }
                if (dsym < 0 || dsym >= 30) return fail(inf, "invalid distance code");
                dextra = getBits(inf, distExtra[dsym]);
                if (dextra < 0) {
                    if (inf->stream) {
                        snapRestore(inf, &snap);
                        inf->needInput = 1;
                        return 2;
                    }
                    return fail(inf, "stream ends inside a distance");
                }
                dist = (unsigned)distBase[dsym] + (unsigned)dextra;
                if (dist > inf->produced || dist > WINDOW) return fail(inf, "distance reaches before the start of the data");
                for (i = 0; i < len; i++) {
                    uint8_t b = inf->win[(inf->winPos - dist) & (WINDOW - 1)];
                    inf->pend[i] = b;
                    emitByte(inf, b);
                }
                inf->pendLen = (int)len;
                inf->pendPos = 0;
                if (!inf->stream && inf->produced > inf->declared)
                    return fail(inf, "stream holds more data than the directory says");
                return 1;
            }
        }
    }
}

ApakInflate *apak_inflateOpen(const uint8_t *src, size_t srcLen, uint64_t outLen, char *err, size_t cap) {
    ApakInflate *inf = (ApakInflate *)calloc(1, sizeof *inf);
    if (!inf) {
        if (err && cap) snprintf(err, cap, "out of memory for the inflater");
        return NULL;
    }
    inf->in = src;
    inf->inLen = srcLen;
    inf->declared = outLen;
    if (!src && srcLen) {
        apak_inflateClose(inf);
        if (err && cap) snprintf(err, cap, "no compressed data");
        return NULL;
    }
    return inf;
}

long apak_inflateRead(ApakInflate *inf, void *buf, size_t n) {
    uint8_t *out = (uint8_t *)buf;
    size_t got = 0;
    if (!inf) return -1;
    if (n > 0) inf->needInput = 0;
    while (got < n) {
        int r = fillPend(inf);
        size_t take;
        if (r < 0) return got ? (long)got : -1;
        if (r == 0 || r == 2) break;
        take = (size_t)(inf->pendLen - inf->pendPos);
        if (take > n - got) take = n - got;
        memcpy(out + got, inf->pend + inf->pendPos, take);
        inf->pendPos += (int)take;
        got += take;
    }
    return (long)got;
}

ApakInflate *apak_inflateOpenStream(void) {
    ApakInflate *inf = (ApakInflate *)calloc(1, sizeof *inf);
    if (!inf) return NULL;
    inf->stream = 1;
    inf->declared = ~(uint64_t)0;
    return inf;
}

void apak_inflateSetInput(ApakInflate *inf, const uint8_t *src, size_t len) {
    if (!inf) return;
    inf->in = src;
    inf->inLen = len;
    inf->inPos = 0;
}

size_t apak_inflateInputUsed(const ApakInflate *inf) { return inf ? inf->inPos : 0; }
int apak_inflateNeedInput(const ApakInflate *inf) { return inf ? inf->needInput : 0; }

uint64_t apak_inflateProduced(const ApakInflate *inf) { return inf ? inf->produced : 0; }
int apak_inflateDone(const ApakInflate *inf) { return inf ? inf->done : 0; }
const char *apak_inflateError(const ApakInflate *inf) { return inf ? inf->err : "no inflater"; }

void apak_inflateClose(ApakInflate *inf) { free(inf); }

int apak_inflateAll(const uint8_t *src, size_t srcLen, void *out, size_t outLen, size_t *outUsed, char *err,
                    size_t cap) {
    ApakInflate *inf = apak_inflateOpen(src, srcLen, outLen, err, cap);
    size_t got = 0;
    if (outUsed) *outUsed = 0;
    if (!inf) return -1;
    while (got < outLen) {
        long r = apak_inflateRead(inf, (uint8_t *)out + got, outLen - got);
        if (r <= 0) break;
        got += (size_t)r;
    }
    if (got != outLen) {
        if (err && cap) {
            const char *why = apak_inflateError(inf);
            if (why && *why)
                snprintf(err, cap, "%s", why);
            else
                snprintf(err, cap, "inflated %llu of %llu bytes", (unsigned long long)got,
                         (unsigned long long)outLen);
        }
        apak_inflateClose(inf);
        return -1;
    }
    if (!apak_inflateDone(inf)) {
        /* the caller's size was filled but the stream has not ended: it must
         * end here, or the declared size was wrong */
        uint8_t probe;
        long r = apak_inflateRead(inf, &probe, 1);
        if (r != 0) {
            const char *why = apak_inflateError(inf);
            if (err && cap)
                snprintf(err, cap, "%s", (r < 0 && why && *why) ? why : "stream continues past the declared size");
            apak_inflateClose(inf);
            return -1;
        }
    }
    if (apak_inflateProduced(inf) != outLen) {
        if (err && cap) snprintf(err, cap, "inflated %llu of %llu bytes", (unsigned long long)apak_inflateProduced(inf),
                                 (unsigned long long)outLen);
        apak_inflateClose(inf);
        return -1;
    }
    if (outUsed) *outUsed = outLen;
    apak_inflateClose(inf);
    return 0;
}

/* ── zlib's raw inflate API, for engines that bring their own zlib ──────
 * Unity's libunity.so calls inflateInit2_(strm, -15, ...), inflate() and
 * inflateEnd() to read deflated APK entries. It asks for raw DEFLATE
 * (windowBits -15) and streams input and output in chunks, so this wraps the
 * streaming decoder above in z_stream's ABI. The layout matches zlib's
 * z_stream on LP64 (112 bytes, which is what Unity passes as stream_size). */
typedef struct {
    uint8_t *next_in;
    unsigned avail_in;
    unsigned long total_in;
    uint8_t *next_out;
    unsigned avail_out;
    unsigned long total_out;
    char *msg;
    void *state;
    void *(*zalloc)(void *, unsigned, unsigned);
    void (*zfree)(void *, void *);
    void *opaque;
    int data_type;
    unsigned long adler;
    unsigned long reserved;
} ApakZStream;

typedef struct {
    ApakInflate *inf;
    uint8_t *ibuf;
    size_t ibufCap;
    size_t ibufLen;
    size_t base;
    int finished;
    int failed;
    int wrap;       /* 0 raw, 1 zlib header pending, 2 header parsed */
    int hdrN;
    uint8_t hdr[2];
} ApakZState;

static int zReserve(ApakZState *st, size_t need) {
    size_t cap;
    uint8_t *p;
    if (need <= st->ibufCap) return 0;
    cap = st->ibufCap ? st->ibufCap : 4096;
    while (cap < need) {
        if (cap > ((size_t)1 << 30)) return -1;
        cap *= 2;
    }
    p = (uint8_t *)realloc(st->ibuf, cap);
    if (!p) return -1;
    st->ibuf = p;
    st->ibufCap = cap;
    return 0;
}

static void zCompact(ApakZState *st) {
    if (st->base == 0) return;
    if (st->base >= st->ibufLen) {
        st->base = 0;
        st->ibufLen = 0;
        return;
    }
    if (st->base < 65536) return;
    memmove(st->ibuf, st->ibuf + st->base, st->ibufLen - st->base);
    st->ibufLen -= st->base;
    st->base = 0;
}

static int zlibInflateInit2(void *vp, int windowBits, const char *version, int stream_size) {
    ApakZStream *s = (ApakZStream *)vp;
    ApakZState *st;
    (void)version;
    if (!s) return -2;
    if (stream_size != (int)sizeof(ApakZStream)) return -6;
    st = (ApakZState *)calloc(1, sizeof *st);
    if (!st) return -4;
    st->inf = apak_inflateOpenStream();
    if (!st->inf) {
        free(st);
        return -4;
    }
    st->wrap = (windowBits > 0 && windowBits < 16) ? 1 : 0;
    s->state = st;
    s->msg = NULL;
    s->total_in = 0;
    s->total_out = 0;
    s->adler = 1;
    s->data_type = 2;
    return 0;
}

static int zlibInflate(void *vp, int flush) {
    ApakZStream *s = (ApakZStream *)vp;
    ApakZState *st;
    (void)flush;
    if (!s || !(st = (ApakZState *)s->state)) return -2;
    if (st->failed) return -3;
    if (st->finished) return 1;
    if (s->avail_in > 0 && s->next_in) {
        if (zReserve(st, st->ibufLen + s->avail_in) != 0) return -4;
        memcpy(st->ibuf + st->ibufLen, s->next_in, s->avail_in);
        st->ibufLen += s->avail_in;
        s->total_in += s->avail_in;
        s->next_in += s->avail_in;
        s->avail_in = 0;
    }
    if (st->wrap == 1) {
        while (st->hdrN < 2 && st->base < st->ibufLen) st->hdr[st->hdrN++] = st->ibuf[st->base++];
        if (st->hdrN < 2) {
            zCompact(st);
            return 0;
        }
        if ((((unsigned)st->hdr[0] << 8) | st->hdr[1]) % 31 != 0 || (st->hdr[0] & 0x0f) != 8) {
            st->failed = 1;
            return -3;
        }
        st->wrap = 2;
    }
    for (;;) {
        long r;
        size_t used;
        if (s->avail_out == 0) break;
        apak_inflateSetInput(st->inf, st->ibuf + st->base, st->ibufLen - st->base);
        r = apak_inflateRead(st->inf, s->next_out, s->avail_out);
        used = apak_inflateInputUsed(st->inf);
        st->base += used;
        if (r > 0) {
            s->next_out += r;
            s->avail_out -= (unsigned)r;
            s->total_out += (unsigned long)r;
        }
        if (apak_inflateDone(st->inf)) {
            st->finished = 1;
            break;
        }
        if (apak_inflateError(st->inf)[0]) {
            st->failed = 1;
            s->msg = (char *)apak_inflateError(st->inf);
            return -3;
        }
        if (apak_inflateNeedInput(st->inf)) break;
        if (r == 0 && used == 0) break;
    }
    zCompact(st);
    return st->finished ? 1 : 0;
}

static int zlibInflateEnd(void *vp) {
    ApakZStream *s = (ApakZStream *)vp;
    ApakZState *st;
    if (!s) return -2;
    st = (ApakZState *)s->state;
    if (!st) return 0;
    if (st->inf) apak_inflateClose(st->inf);
    free(st->ibuf);
    free(st);
    s->state = NULL;
    return 0;
}

const ApakSym apak_zlibFallbacks[] = {
    { "inflateInit2_", (void *)zlibInflateInit2 },
    { "inflate", (void *)zlibInflate },
    { "inflateEnd", (void *)zlibInflateEnd },
    { NULL, NULL },
};
