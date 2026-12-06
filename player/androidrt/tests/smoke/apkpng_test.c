/* apkpng_test.c — the PNG decoder an APK's drawables are read with.
 *
 * An app's icons and bitmaps are PNGs, and this runtime decodes them itself
 * (src/apkpng.c on top of inflate.c). The test writes the PNG variants an
 * aapt-built APK actually ships — truecolour with alpha, an 8-bit palette
 * with transparency, a 4-bit palette, rows written with different filters —
 * into memory byte by byte (real CRCs, a real zlib stream) and checks every
 * pixel that comes back. It also checks that a corrupt stream, a truncated
 * file and an interlaced image are refused with a reason rather than read.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkpng.h"

static int g_failures;
static int g_checks;

static void check(int ok, const char *what) {
    g_checks++;
    if (!ok) {
        g_failures++;
        printf("FAIL: %s\n", what);
    } else {
        printf("PASS: %s\n", what);
    }
}

/* ── a PNG writer, so the decoder has real files to read ─────────────── */

typedef struct {
    uint8_t *p;
    size_t n, cap;
    int oom;
} Buf;

static void bufPut(Buf *b, const void *p, size_t n) {
    if (b->oom || b->n + n > b->cap) {
        size_t cap = b->cap ? b->cap : 256;
        uint8_t *np;
        while (cap < b->n + n) cap *= 2;
        np = (uint8_t *)realloc(b->p, cap);
        if (!np) {
            b->oom = 1;
            return;
        }
        b->p = np;
        b->cap = cap;
    }
    memcpy(b->p + b->n, p, n);
    b->n += n;
}
static void bufByte(Buf *b, unsigned v) {
    uint8_t x = (uint8_t)v;
    bufPut(b, &x, 1);
}
static void bufU32(Buf *b, uint32_t v) {
    uint8_t x[4] = {(uint8_t)(v >> 24), (uint8_t)(v >> 16), (uint8_t)(v >> 8), (uint8_t)v};
    bufPut(b, x, 4);
}

static uint32_t crc32of(const uint8_t *p, size_t n) {
    uint32_t c = 0xffffffffu;
    size_t i;
    int k;
    for (i = 0; i < n; i++) {
        c ^= p[i];
        for (k = 0; k < 8; k++) c = (c >> 1) ^ (0xedb88320u & (uint32_t) - (int32_t)(c & 1u));
    }
    return c ^ 0xffffffffu;
}

static uint32_t adler32of(const uint8_t *p, size_t n) {
    uint32_t a = 1, b = 0;
    size_t i;
    for (i = 0; i < n; i++) {
        a = (a + p[i]) % 65521u;
        b = (b + a) % 65521u;
    }
    return (b << 16) | a;
}

static void pngChunk(Buf *b, const char *type, const uint8_t *data, size_t n) {
    Buf crcBuf;
    uint32_t crc;
    memset(&crcBuf, 0, sizeof crcBuf);
    bufU32(b, (uint32_t)n);
    bufPut(b, type, 4);
    if (n) bufPut(b, data, n);
    bufPut(&crcBuf, type, 4);
    if (n) bufPut(&crcBuf, data, n);
    crc = crc32of(crcBuf.p, crcBuf.n);
    free(crcBuf.p);
    bufU32(b, crc);
}

/* A zlib stream around `raw`: a header, DEFLATE stored blocks (the format's
 * simplest block type, which needs no Huffman table), and an Adler-32. */
static void zlibStored(Buf *z, const uint8_t *raw, size_t n) {
    size_t at = 0;
    bufByte(z, 0x78);
    bufByte(z, 0x01);
    do {
        size_t chunk = n - at > 65535 ? 65535 : n - at;
        int last = at + chunk >= n;
        bufByte(z, last ? 1 : 0);
        bufByte(z, (unsigned)(chunk & 0xff));
        bufByte(z, (unsigned)(chunk >> 8));
        bufByte(z, (unsigned)(~chunk & 0xff));
        bufByte(z, (unsigned)((~chunk >> 8) & 0xff));
        if (chunk) bufPut(z, raw + at, chunk);
        at += chunk;
    } while (at < n);
    bufU32(z, adler32of(raw, n));
}

/* Build a PNG: IHDR (the given depth/colour type/interlace), optional PLTE
 * and tRNS, then the filtered rows in `raw` as one IDAT. */
static uint8_t *pngBuild(int w, int h, int depth, int colorType, int interlace, const uint8_t *pal, int palN,
                         const uint8_t *trns, int trnsN, const uint8_t *raw, size_t rawLen, size_t *outLen) {
    Buf out, idat;
    uint8_t ihdr[13];
    memset(&out, 0, sizeof out);
    memset(&idat, 0, sizeof idat);
    bufPut(&out, "\x89PNG\r\n\x1a\n", 8);
    ihdr[0] = (uint8_t)(w >> 24);
    ihdr[1] = (uint8_t)(w >> 16);
    ihdr[2] = (uint8_t)(w >> 8);
    ihdr[3] = (uint8_t)w;
    ihdr[4] = (uint8_t)(h >> 24);
    ihdr[5] = (uint8_t)(h >> 16);
    ihdr[6] = (uint8_t)(h >> 8);
    ihdr[7] = (uint8_t)h;
    ihdr[8] = (uint8_t)depth;
    ihdr[9] = (uint8_t)colorType;
    ihdr[10] = 0;
    ihdr[11] = 0;
    ihdr[12] = (uint8_t)interlace;
    pngChunk(&out, "IHDR", ihdr, 13);
    if (pal && palN > 0) pngChunk(&out, "PLTE", pal, (size_t)palN * 3);
    if (trns && trnsN > 0) pngChunk(&out, "tRNS", trns, (size_t)trnsN);
    zlibStored(&idat, raw, rawLen);
    pngChunk(&out, "IDAT", idat.p, idat.n);
    free(idat.p);
    pngChunk(&out, "IEND", NULL, 0);
    if (out.oom) {
        free(out.p);
        out.p = NULL;
    }
    if (outLen) *outLen = out.n;
    return out.p;
}

/* ── the images the checks read ──────────────────────────────────────── */

static const uint8_t RGBA[12][4] = {
    {255, 0, 0, 255},   {0, 255, 0, 255},   {0, 0, 255, 255},   {255, 255, 0, 128},
    {10, 20, 30, 255},  {40, 50, 60, 255},  {70, 80, 90, 255},  {100, 110, 120, 255},
    {0, 0, 0, 0},       {255, 255, 255, 255}, {128, 128, 128, 255}, {1, 2, 3, 4},
};

/* Row 0 unfiltered, row 1 with Sub, row 2 with Paeth — the filters aapt's
 * PNG writer picks per row. */
static void filteredRows(uint8_t *raw, int w, int h) {
    size_t rowBytes = (size_t)w * 4;
    int y;
    for (y = 0; y < h; y++) {
        uint8_t *row = raw + (size_t)y * (rowBytes + 1);
        size_t i;
        row[0] = y == 0 ? 0 : (y == 1 ? 1 : 4);
        if (y == 1) {
            for (i = 0; i < rowBytes; i++)
                row[1 + i] = (uint8_t)(RGBA[y * w + i / 4][i % 4] - (i >= 4 ? RGBA[y * w + (i - 4) / 4][(i - 4) % 4] : 0));
        } else if (y == 2) {
            for (i = 0; i < rowBytes; i++) {
                const uint8_t *cur = RGBA[y * w + i / 4];
                const uint8_t *up = RGBA[(y - 1) * w + i / 4];
                const uint8_t *ul = i >= 4 ? RGBA[(y - 1) * w + (i - 4) / 4] : NULL;
                int a = i >= 4 ? RGBA[y * w + (i - 4) / 4][(i - 4) % 4] : 0;
                int b = up[i % 4];
                int c = ul ? ul[(i - 4) % 4] : 0;
                int p = a + b - c, pa = abs(p - a), pb = abs(p - b), pc = abs(p - c);
                int pred = (pa <= pb && pa <= pc) ? a : (pb <= pc ? b : c);
                row[1 + i] = (uint8_t)(cur[i % 4] - pred);
            }
        } else {
            for (i = 0; i < rowBytes; i++) row[1 + i] = RGBA[y * w + i / 4][i % 4];
        }
    }
}

static int samePixel(uint32_t got, int r, int g, int b, int a) {
    return got == (((uint32_t)a << 24) | ((uint32_t)r << 16) | ((uint32_t)g << 8) | (uint32_t)b);
}

int main(void) {
    /* 1. truecolour with alpha, 4x3, three different row filters */
    {
        uint8_t raw[(4 * 4 + 1) * 3];
        size_t len = 0;
        uint8_t *png;
        ApakPng *p;
        char err[256];
        int x, y, ok = 1;
        filteredRows(raw, 4, 3);
        png = pngBuild(4, 3, 8, 6, 0, NULL, 0, NULL, 0, raw, sizeof raw, &len);
        check(png != NULL, "the test can write a truecolour PNG");
        if (!png) return 1;
        err[0] = 0;
        p = apak_pngDecode(png, len, err, sizeof err);
        check(p != NULL, "a truecolour-with-alpha PNG decodes");
        if (!p) {
            printf("  (%s)\n", err);
            free(png);
            return 1;
        }
        check(apak_pngWidth(p) == 4 && apak_pngHeight(p) == 3, "its dimensions came from the header");
        for (y = 0; y < 3; y++)
            for (x = 0; x < 4; x++) {
                uint32_t px = apak_pngPixels(p)[y * 4 + x];
                const uint8_t *c = RGBA[y * 4 + x];
                if (!samePixel(px, c[0], c[1], c[2], c[3])) ok = 0;
            }
        check(ok, "every pixel matches, through the Sub and Paeth filters");
        {
            uint32_t *copy;
            int w = 0, h = 0;
            copy = apak_pngCopyPixels(p, &w, &h);
            check(copy != NULL && w == 4 && h == 3 && copy[3] == 0x80ffff00u, "its pixels copy out unchanged");
            free(copy);
        }
        apak_pngClose(p);
        free(png);
    }
    /* 2. an 8-bit palette with tRNS: index 0 is transparent */
    {
        uint8_t pal[3 * 3] = {0, 0, 0, 255, 0, 0, 0, 255, 0};
        uint8_t trns[3] = {0, 255};
        uint8_t raw[4 * 2] = {0, 0, 1, 2, 0, 2, 1, 0};
        size_t len = 0;
        uint8_t *png;
        ApakPng *p;
        char err[256];
        err[0] = 0;
        png = pngBuild(3, 2, 8, 3, 0, pal, 3, trns, 2, raw, sizeof raw, &len);
        p = png ? apak_pngDecode(png, len, err, sizeof err) : NULL;
        check(p != NULL, "an 8-bit palette PNG decodes");
        if (p) {
            const uint32_t *px = apak_pngPixels(p);
            check(samePixel(px[0], 0, 0, 0, 0), "a palette index with a tRNS entry is transparent");
            check(samePixel(px[1], 255, 0, 0, 255), "a palette index without one is opaque");
            check(samePixel(px[2], 0, 255, 0, 255), "the palette's colours reach the pixels");
            check(samePixel(px[5], 0, 0, 0, 0), "the second row is read too");
            apak_pngClose(p);
        }
        free(png);
    }
    /* 3. a 4-bit palette: two indices packed in one byte */
    {
        uint8_t pal[3 * 3] = {10, 20, 30, 40, 50, 60, 70, 80, 90};
        uint8_t raw[2] = {0, 0x02};
        size_t len = 0;
        uint8_t *png;
        ApakPng *p;
        char err[256];
        err[0] = 0;
        png = pngBuild(2, 1, 4, 3, 0, pal, 3, NULL, 0, raw, sizeof raw, &len);
        p = png ? apak_pngDecode(png, len, err, sizeof err) : NULL;
        check(p != NULL, "a 4-bit palette PNG decodes");
        if (p) {
            const uint32_t *px = apak_pngPixels(p);
            check(samePixel(px[0], 10, 20, 30, 255), "the high nibble is the first pixel");
            check(samePixel(px[1], 70, 80, 90, 255), "the low nibble is the second");
            apak_pngClose(p);
        }
        free(png);
    }
    /* 4. bytes that are not a PNG, a truncated file and interlacing: each
     * is a clean refusal with a reason, never a crash or a half image */
    {
        char err[256];
        ApakPng *p;
        err[0] = 0;
        p = apak_pngDecode("not a png at all", 16, err, sizeof err);
        check(p == NULL && err[0], "bytes that are not a PNG are refused with a reason");
        apak_pngClose(p);
    }
    {
        uint8_t raw[(4 * 4 + 1) * 3];
        size_t len = 0;
        uint8_t *png;
        char err[256];
        ApakPng *p;
        filteredRows(raw, 4, 3);
        png = pngBuild(4, 3, 8, 6, 0, NULL, 0, NULL, 0, raw, sizeof raw, &len);
        if (png) {
            /* break the DEFLATE block header inside the IDAT chunk: the
             * inflate decoder reports it instead of producing pixels */
            size_t at;
            for (at = 8; at + 8 < len; at++) {
                if (memcmp(png + at + 4, "IDAT", 4) == 0) break;
            }
            /* the chunk's data: 2 zlib header bytes, then the DEFLATE block */
            if (at + 8 + 2 < len) png[at + 8 + 2] ^= 0xff;
            err[0] = 0;
            p = apak_pngDecode(png, len, err, sizeof err);
            check(p == NULL && err[0], "a corrupt image is refused with a reason");
            apak_pngClose(p);
            free(png);
        }
        /* a truncated last chunk: its length runs past the file's end */
        png = pngBuild(4, 3, 8, 6, 0, NULL, 0, NULL, 0, raw, sizeof raw, &len);
        if (png && len > 20) {
            err[0] = 0;
            p = apak_pngDecode(png, len - 20, err, sizeof err);
            check(p == NULL && err[0], "a truncated PNG is refused with a reason");
            apak_pngClose(p);
            free(png);
        }
    }
    {
        uint8_t raw[4] = {0, 0, 0, 0};
        size_t len = 0;
        uint8_t *png;
        char err[256];
        ApakPng *p;
        err[0] = 0;
        png = pngBuild(1, 1, 8, 6, 1, NULL, 0, NULL, 0, raw, 2, &len);
        p = png ? apak_pngDecode(png, len, err, sizeof err) : NULL;
        check(p == NULL && strstr(err, "interlaced") != NULL, "an interlaced PNG is refused, naming the reason");
        apak_pngClose(p);
        free(png);
    }
    printf("%s: %d checks, %d failed\n", g_failures ? "FAILURE" : "SUCCESS", g_checks, g_failures);
    return g_failures ? 1 : 0;
}
