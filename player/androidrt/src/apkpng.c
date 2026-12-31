/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
#include "apkpng.h"
#include "inflate.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

struct ApakPng {
    int w, h;
    uint32_t *px;
};

static uint32_t be32(const uint8_t *p) {
    return ((uint32_t)p[0] << 24) | ((uint32_t)p[1] << 16) | ((uint32_t)p[2] << 8) | (uint32_t)p[3];
}
static uint32_t be16(const uint8_t *p) { return ((uint32_t)p[0] << 8) | (uint32_t)p[1]; }

static int fail(char *err, size_t cap, const char *why) {
    if (err && cap) snprintf(err, cap, "%s", why);
    return 0;
}

static int isPng(const uint8_t *p, size_t len) {
    static const uint8_t sig[8] = {0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a};
    return len >= 8 && memcmp(p, sig, 8) == 0;
}

/* The zlib stream a PNG's IDAT holds: a 2-byte header, then raw DEFLATE. */
static int zlibStream(const uint8_t *z, size_t n, char *err, size_t cap) {
    unsigned cmf, flg;
    if (n < 6) return fail(err, cap, "PNG image data is truncated");
    cmf = z[0];
    flg = z[1];
    if ((cmf & 0x0f) != 8) return fail(err, cap, "PNG image data is not a deflate stream");
    if (flg & 0x20) return fail(err, cap, "PNG image data uses a preset dictionary, which is not decoded");
    if ((((unsigned)cmf << 8) | flg) % 31 != 0) return fail(err, cap, "PNG image data has a broken zlib header");
    return 1;
}

static int paeth(int a, int b, int c) {
    int p = a + b - c, pa = p > a ? p - a : a - p, pb = p > b ? p - b : b - p, pc = p > c ? p - c : c - p;
    if (pa <= pb && pa <= pc) return a;
    return pb <= pc ? b : c;
}

/* Undo the per-row filters in place: each row is a filter byte and then its
 * bytes, the way the PNG spec packs them. */
static int unfilter(uint8_t *raw, int h, size_t rowBytes, int bpp, char *err, size_t cap) {
    int y;
    size_t i;
    for (y = 0; y < h; y++) {
        uint8_t *row = raw + (size_t)y * (rowBytes + 1);
        uint8_t *cur = row + 1;
        uint8_t *prev = y ? raw + (size_t)(y - 1) * (rowBytes + 1) + 1 : NULL;
        switch (row[0]) {
        case 0:
            break;
        case 1:
            for (i = (size_t)bpp; i < rowBytes; i++) cur[i] = (uint8_t)(cur[i] + cur[i - (size_t)bpp]);
            break;
        case 2:
            if (prev)
                for (i = 0; i < rowBytes; i++) cur[i] = (uint8_t)(cur[i] + prev[i]);
            break;
        case 3:
            for (i = 0; i < rowBytes; i++) {
                unsigned a = i >= (size_t)bpp ? cur[i - (size_t)bpp] : 0;
                unsigned b = prev ? prev[i] : 0;
                cur[i] = (uint8_t)(cur[i] + ((a + b) >> 1));
            }
            break;
        case 4:
            for (i = 0; i < rowBytes; i++) {
                unsigned a = i >= (size_t)bpp ? cur[i - (size_t)bpp] : 0;
                unsigned b = prev ? prev[i] : 0;
                unsigned c = (prev && i >= (size_t)bpp) ? prev[i - (size_t)bpp] : 0;
                cur[i] = (uint8_t)(cur[i] + (unsigned)paeth((int)a, (int)b, (int)c));
            }
            break;
        default:
            return fail(err, cap, "PNG row filter is not one the format defines");
        }
    }
    return 1;
}

/* A sample at `bit` bits per pixel from a row, at index `n`. */
static unsigned sampleAt(const uint8_t *row, int depth, int n) {
    if (depth == 8) return row[n];
    {
        int perByte = 8 / depth;
        int byte = n / perByte, shift = 8 - depth * (n % perByte) - depth;
        return (unsigned)((row[byte] >> shift) & ((1u << depth) - 1u));
    }
}

static unsigned scaleTo8(unsigned v, int depth) {
    if (depth == 8) return v;
    return v * 255u / ((1u << depth) - 1u);
}

ApakPng *apak_pngDecode(const void *data, size_t len, char *err, size_t cap) {
    const uint8_t *p = (const uint8_t *)data;
    uint8_t pal[256][3];
    uint8_t alpha[256];
    int palN = 0, alphaN = 0;
    uint32_t trnsGray = 0, trnsRGB = 0;
    int hasTrnsGray = 0, hasTrnsRGB = 0;
    int w = 0, h = 0, depth = 0, ctype = 0, interlace = 0, sawHeader = 0, sawEnd = 0;
    uint8_t *idat = NULL;
    size_t idatN = 0, idatCap = 0, off = 8;
    uint8_t *raw = NULL;
    size_t rowBytes, rawLen;
    int bitsPerPixel, bpp;
    ApakPng *out;

    if (!data || !isPng(p, len)) {
        fail(err, cap, "not a PNG image");
        return NULL;
    }
    /* Every chunk: length, type, data, CRC. Unknown critical chunks are not
     * decoded, but an app's drawables never carry one. */
    while (off + 12 <= len && !sawEnd) {
        uint32_t clen = be32(p + off);
        const uint8_t *type = p + off + 4;
        const uint8_t *body = p + off + 8;
        if (clen > 0x7fffffffu || off + 12 + (size_t)clen > len) {
            fail(err, cap, "PNG chunk runs past the end of the file");
            goto bad;
        }
        if (memcmp(type, "IHDR", 4) == 0) {
            if (clen < 13) {
                fail(err, cap, "PNG header chunk is short");
                goto bad;
            }
            w = (int)be32(body);
            h = (int)be32(body + 4);
            depth = body[8];
            ctype = body[9];
            interlace = body[12];
            sawHeader = 1;
        } else if (memcmp(type, "PLTE", 4) == 0) {
            size_t i;
            for (i = 0; i + 2 < clen && palN < 256; i += 3) {
                pal[palN][0] = body[i];
                pal[palN][1] = body[i + 1];
                pal[palN][2] = body[i + 2];
                palN++;
            }
        } else if (memcmp(type, "tRNS", 4) == 0) {
            if (ctype == 3) {
                size_t i;
                for (i = 0; i < clen && i < 256; i++) alpha[i] = body[i];
                alphaN = (int)(clen < 256 ? clen : 256);
            } else if (ctype == 0 && clen >= 2) {
                trnsGray = be16(body);
                hasTrnsGray = 1;
            } else if (ctype == 2 && clen >= 6) {
                /* the samples are 16-bit, but an 8-bit image uses their low byte */
                trnsRGB = ((be16(body) & 0xffu) << 16) | ((be16(body + 2) & 0xffu) << 8) | (be16(body + 4) & 0xffu);
                hasTrnsRGB = 1;
            }
        } else if (memcmp(type, "IDAT", 4) == 0) {
            if (idatN + clen > idatCap) {
                size_t want = idatCap ? idatCap : 4096;
                uint8_t *np;
                while (want < idatN + clen) want *= 2;
                np = (uint8_t *)realloc(idat, want);
                if (!np) {
                    fail(err, cap, "no memory for the PNG image data");
                    goto bad;
                }
                idat = np;
                idatCap = want;
            }
            memcpy(idat + idatN, body, clen);
            idatN += clen;
        } else if (memcmp(type, "IEND", 4) == 0) {
            sawEnd = 1;
        }
        off += 12 + (size_t)clen;
    }
    if (!sawHeader) {
        fail(err, cap, "PNG has no header chunk");
        goto bad;
    }
    if (w < 1 || h < 1 || w > 8192 || h > 8192) {
        fail(err, cap, "PNG dimensions are outside what this runtime decodes");
        goto bad;
    }
    if (interlace) {
        fail(err, cap, "an interlaced PNG is not decoded");
        goto bad;
    }
    if (!(ctype == 0 || ctype == 2 || ctype == 3 || ctype == 4 || ctype == 6)) {
        fail(err, cap, "PNG colour type is not one the format defines");
        goto bad;
    }
    if (!(depth == 1 || depth == 2 || depth == 4 || depth == 8)) {
        fail(err, cap, "PNG bit depth is not one the format defines");
        goto bad;
    }
    if (ctype != 0 && ctype != 3 && depth != 8) {
        fail(err, cap, "a PNG with an alpha channel must be 8 bits deep");
        goto bad;
    }
    if (ctype == 3 && palN == 0) {
        fail(err, cap, "a palette PNG carries no palette");
        goto bad;
    }
    bitsPerPixel = ctype == 0 ? depth : (ctype == 2 ? 3 * depth : (ctype == 3 ? depth : (ctype == 4 ? 2 * depth : 4 * depth)));
    bpp = (bitsPerPixel + 7) / 8;
    rowBytes = ((size_t)w * (size_t)bitsPerPixel + 7) / 8;
    rawLen = ((size_t)h) * (rowBytes + 1);
    if (rawLen > (size_t)512 << 20) {
        fail(err, cap, "PNG image data is larger than this runtime decodes");
        goto bad;
    }
    if (!idatN || !zlibStream(idat, idatN, err, cap)) goto bad;
    raw = (uint8_t *)calloc(rawLen, 1);
    if (!raw) {
        fail(err, cap, "no memory for the PNG image");
        goto bad;
    }
    {
        size_t used = 0;
        if (apak_inflateAll(idat + 2, idatN - 2, raw, rawLen, &used, err, cap) != 0) {
            if (err && cap && err[0]) {
                char why[256];
                snprintf(why, sizeof why, "PNG image data: %s", err);
                snprintf(err, cap, "%s", why);
            } else {
                fail(err, cap, "PNG image data does not decode");
            }
            goto bad;
        }
    }
    if (!unfilter(raw, h, rowBytes, bpp, err, cap)) goto bad;
    out = (ApakPng *)calloc(1, sizeof *out);
    if (!out) {
        fail(err, cap, "no memory for the PNG image");
        goto bad;
    }
    out->w = w;
    out->h = h;
    out->px = (uint32_t *)calloc((size_t)w * (size_t)h, sizeof(uint32_t));
    if (!out->px) {
        free(out);
        fail(err, cap, "no memory for the PNG image");
        goto bad;
    }
    {
        int x, y;
        for (y = 0; y < h; y++) {
            const uint8_t *row = raw + (size_t)y * (rowBytes + 1) + 1;
            uint32_t *dst = out->px + (size_t)y * (size_t)w;
            for (x = 0; x < w; x++) {
                unsigned r = 0, g = 0, b = 0, a = 255;
                if (ctype == 3) {
                    unsigned idx = sampleAt(row, depth, x);
                    if (idx >= (unsigned)palN) idx = 0;
                    r = pal[idx][0];
                    g = pal[idx][1];
                    b = pal[idx][2];
                    a = idx < (unsigned)alphaN ? alpha[idx] : 255;
                } else if (ctype == 0) {
                    unsigned sample = sampleAt(row, depth, x);
                    r = g = b = scaleTo8(sample, depth);
                    if (hasTrnsGray && sample == trnsGray) a = 0;
                } else if (ctype == 2) {
                    r = row[x * 3];
                    g = row[x * 3 + 1];
                    b = row[x * 3 + 2];
                    if (hasTrnsRGB && trnsRGB == ((r << 16) | (g << 8) | b)) a = 0;
                } else if (ctype == 4) {
                    r = g = b = row[x * 2];
                    a = row[x * 2 + 1];
                } else {
                    r = row[x * 4];
                    g = row[x * 4 + 1];
                    b = row[x * 4 + 2];
                    a = row[x * 4 + 3];
                }
                dst[x] = (a << 24) | (r << 16) | (g << 8) | b;
            }
        }
    }
    free(raw);
    free(idat);
    return out;
bad:
    free(raw);
    free(idat);
    return NULL;
}

void apak_pngClose(ApakPng *p) {
    if (!p) return;
    free(p->px);
    free(p);
}

int apak_pngWidth(const ApakPng *p) { return p ? p->w : 0; }
int apak_pngHeight(const ApakPng *p) { return p ? p->h : 0; }
const uint32_t *apak_pngPixels(const ApakPng *p) { return p ? p->px : NULL; }

uint32_t *apak_pngCopyPixels(const ApakPng *p, int *w, int *h) {
    uint32_t *copy;
    size_t n;
    if (!p || !p->px) return NULL;
    n = (size_t)p->w * (size_t)p->h;
    copy = (uint32_t *)malloc(n * sizeof(uint32_t));
    if (!copy) return NULL;
    memcpy(copy, p->px, n * sizeof(uint32_t));
    if (w) *w = p->w;
    if (h) *h = p->h;
    return copy;
}
