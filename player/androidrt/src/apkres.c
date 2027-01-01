/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* apkres.c — see apkres.h.
 *
 * Two Android binary formats, read straight out of an APK:
 *
 *   resources.arsc  the compiled resource table: a global string pool, one
 *                   package per app (its own type and key string pools), and
 *                   type chunks whose entries are the values R.* names point
 *                   at (a layout's path, a string, a colour, a dimension).
 *   compiled XML    the AXML chunk stream aapt2 writes for a layout file:
 *                   a string pool, a resource map that gives attribute names
 *                   their framework ids, then start/end element events.
 *
 * Both are walked with explicit bounds checks on every read: an APK is the
 * app's, not ours, and a truncated or hand-crafted table must fail cleanly
 * rather than read past the buffer.
 */
#define _GNU_SOURCE
#include <ctype.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "apkres.h"
#include "device.h"

/* The sdk version configurations are matched against until the runtime says
 * otherwise through apak_resSetConfig: the same level actbridge.h plays as. */
#define RES_DEFAULT_SDK 28
#define RES_DEFAULT_DPI 160

#define RES_STRING_POOL 0x0001
#define RES_TABLE 0x0002
#define RES_XML 0x0003
#define RES_XML_START_NS 0x0100
#define RES_XML_END_NS 0x0101
#define RES_XML_START 0x0102
#define RES_XML_END 0x0103
#define RES_XML_RESOURCE_MAP 0x0180
#define RES_TABLE_PACKAGE 0x0200
#define RES_TABLE_TYPE 0x0201
#define RES_TABLE_TYPE_SPEC 0x0202

#define TYPE_REFERENCE 0x01
#define TYPE_STRING 0x03
#define TYPE_FLOAT 0x04
#define TYPE_DIMENSION 0x05
#define TYPE_INT_DEC 0x10
#define TYPE_INT_HEX 0x11
#define TYPE_INT_BOOLEAN 0x12
#define TYPE_INT_COLOR_ARGB8 0x1c
#define TYPE_INT_COLOR_RGB8 0x1d
#define TYPE_INT_COLOR_ARGB4 0x1e
#define TYPE_INT_COLOR_RGB4 0x1f

#define MAX_PACKAGES 16
#define MAX_TYPE_NAME 48
#define MAX_REF_HOPS 8

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | ((uint16_t)p[1] << 8)); }
static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}

/* ── string pools ─────────────────────────────────────────────────── */

typedef struct {
    const uint8_t *base; /* chunk start */
    uint32_t size;       /* chunk size */
    uint32_t count;
    uint32_t stringsStart;
    int utf8;
} StrPool;

/* Initialise a pool from a chunk at `chunk` whose whole header must be inside
 * [chunk, chunk + avail). Returns 0 when it really is a string pool. */
static int poolInit(StrPool *p, const uint8_t *chunk, size_t avail, char *err, size_t cap) {
    uint32_t headerSize, size;
    memset(p, 0, sizeof *p);
    if (avail < 28) {
        if (err && cap) snprintf(err, cap, "string pool is truncated");
        return -1;
    }
    if (rd16(chunk) != RES_STRING_POOL) {
        if (err && cap) snprintf(err, cap, "not a string pool (type 0x%04x)", rd16(chunk));
        return -1;
    }
    headerSize = rd16(chunk + 2);
    size = rd32(chunk + 4);
    if (headerSize < 28 || size < headerSize || size > avail) {
        if (err && cap) snprintf(err, cap, "string pool header is wrong (size %u of %zu)", size, avail);
        return -1;
    }
    p->base = chunk;
    p->size = size;
    p->count = rd32(chunk + 8);
    p->stringsStart = rd32(chunk + 20);
    p->utf8 = (rd32(chunk + 16) & 0x100u) != 0;
    if (p->count > (size - headerSize) / 4u) {
        if (err && cap) snprintf(err, cap, "string pool claims %u strings", p->count);
        return -1;
    }
    if (p->stringsStart < headerSize || p->stringsStart > size) {
        if (err && cap) snprintf(err, cap, "string pool's stringsStart is out of range");
        return -1;
    }
    return 0;
}

/* Copy string #idx as UTF-8 into out. Returns 0 on success. */
static int poolString(const StrPool *p, uint32_t idx, char *out, size_t cap) {
    uint32_t off;
    const uint8_t *s, *end;
    size_t n = 0;
    if (!cap) return -1;
    out[0] = '\0';
    if (!p->base || idx >= p->count) return -1;
    off = rd32(p->base + 28 + 4u * idx);
    /* offset 0 is the first string, not a missing one */
    if ((uint64_t)p->stringsStart + off >= p->size) return -1;
    s = p->base + p->stringsStart + off;
    end = p->base + p->size;
    if (p->utf8) {
        uint32_t utf8Len;
        /* UTF-16 length first (unused), then the UTF-8 byte length. */
        if (s >= end) return -1;
        if (*s & 0x80) {
            if (s + 1 >= end) return -1;
            s += 2;
        } else {
            s += 1;
        }
        if (s >= end) return -1;
        if (*s & 0x80) {
            if (s + 1 >= end) return -1;
            utf8Len = ((uint32_t)(s[0] & 0x7f) << 8) | s[1];
            s += 2;
        } else {
            utf8Len = *s++;
        }
        while (utf8Len-- && s < end && *s && n + 1 < cap) out[n++] = (char)*s++;
    } else {
        uint32_t len;
        if (s + 2 > end) return -1;
        len = rd16(s);
        s += 2;
        if (len & 0x8000u) {
            if (s + 2 > end) return -1;
            len = ((len & 0x7fffu) << 16) | rd16(s);
            s += 2;
        }
        while (len-- && s + 2 <= end) {
            uint32_t c = rd16(s);
            s += 2;
            if (c >= 0xd800 && c < 0xdc00 && len && s + 2 <= end) {
                uint32_t lo = rd16(s);
                if (lo >= 0xdc00 && lo < 0xe000) {
                    c = 0x10000 + ((c - 0xd800) << 10) + (lo - 0xdc00);
                    s += 2;
                    len--;
                }
            }
            if (c < 0x80) {
                if (n + 1 >= cap) break;
                out[n++] = (char)c;
            } else if (c < 0x800) {
                if (n + 2 >= cap) break;
                out[n++] = (char)(0xc0 | (c >> 6));
                out[n++] = (char)(0x80 | (c & 0x3f));
            } else if (c < 0x10000) {
                if (n + 3 >= cap) break;
                out[n++] = (char)(0xe0 | (c >> 12));
                out[n++] = (char)(0x80 | ((c >> 6) & 0x3f));
                out[n++] = (char)(0x80 | (c & 0x3f));
            } else {
                if (n + 4 >= cap) break;
                out[n++] = (char)(0xf0 | (c >> 18));
                out[n++] = (char)(0x80 | ((c >> 12) & 0x3f));
                out[n++] = (char)(0x80 | ((c >> 6) & 0x3f));
                out[n++] = (char)(0x80 | (c & 0x3f));
            }
        }
    }
    out[n] = '\0';
    return 0;
}

/* ── resources.arsc ───────────────────────────────────────────────── */

typedef struct {
    uint32_t id; /* package id, e.g. 0x7f */
    char name[192];
    StrPool types;
    StrPool keys;
} Pkg;

typedef struct {
    uint32_t pkg;
    uint8_t typeId;
    const uint8_t *chunk;
    uint32_t headerSize;
    int spec;         /* how many configuration qualifiers it sets */
    uint16_t sdkVersion;
    uint16_t density;
    uint8_t orientation; /* 1 portrait, 2 landscape, 0 unqualified */
    char language[4];    /* lowercase language, "" when the chunk has none */
    char country[4];     /* uppercase region, "" when the chunk has none */
} TypeChunk;

struct ApakRes {
    const uint8_t *base;
    size_t len;
    int sdkVersion;   /* the device's, for configuration matching */
    int dpi;
    int orientation;  /* 1 portrait, 2 landscape, 0 any */
    char language[4]; /* the device locale resources resolve for */
    char country[4];
    StrPool global;
    Pkg pkgs[MAX_PACKAGES];
    int npkgs;
    /* One entry per type chunk — one per resource type *and configuration* —
     * grown as the table is scanned: a modern APK carries hundreds of them
     * (one per density, locale and sdk version its resources are qualified
     * for), and a fixed cap silently dropped the types after it, which is how
     * an app's whole style table can go missing. */
    TypeChunk *types;
    int ntypes;
    int captypes;
    char (*typeNames)[MAX_TYPE_NAME];
};

/* Room for one more type chunk (and its type name), doubling the array. */
static int growTypes(ApakRes *r) {
    int ncap = r->captypes ? r->captypes * 2 : 256;
    TypeChunk *t = realloc(r->types, (size_t)ncap * sizeof *t);
    char(*names)[MAX_TYPE_NAME];
    if (!t) return -1;
    r->types = t;
    names = realloc(r->typeNames, (size_t)ncap * sizeof *names);
    if (!names) return -1;
    r->typeNames = names;
    r->captypes = ncap;
    return 0;
}

/* How specific a type chunk's configuration is, and which device it applies
 * to: the number of qualifier axes it sets (0 for the default configuration),
 * its sdk version and its density. Resolution prefers a more specific
 * configuration that applies to this device, which is how aapt2's qualified
 * res/layout-v1/X wins over the empty default res/layout/X beside it. The
 * offsets follow ResTable_config: mcc/mnc (4,6), language/country (8..11),
 * orientation/touchscreen/density (12,13,14), input (16..19), screen size
 * (20,22) and sdk version (24). */
/* ResTable_config language and country fields: two ASCII characters, or a
 * three-letter code packed into the same two bytes (high bit set), as AOSP's
 * ResTable_config::unpackLanguageOrRegion decodes them. */
static void unpackCode(const uint8_t *in, char base, char *out) {
    if (in[0] & 0x80) {
        unsigned first = in[1] & 0x1f;
        unsigned second = ((in[1] & 0xe0) >> 5) | ((in[0] & 0x03) << 3);
        unsigned third = (in[0] & 0x7c) >> 2;
        out[0] = (char)(first + base);
        out[1] = (char)(second + base);
        out[2] = (char)(third + base);
        out[3] = 0;
        return;
    }
    if (!in[0] && !in[1]) {
        out[0] = 0;
        return;
    }
    out[0] = (char)in[0];
    out[1] = in[1] ? (char)in[1] : 0;
    out[2] = 0;
}

static void configSpecs(const uint8_t *cfg, size_t avail, TypeChunk *t) {
    uint32_t size;
    int spec = 0;
    if (!cfg || avail < 4) return;
    size = rd32(cfg);
    if (size < 4) return;
    if (size > avail) size = (uint32_t)avail;
    if (size > 8 && (rd16(cfg + 4) || rd16(cfg + 6))) spec++;              /* mcc/mnc */
    if (size >= 12) {
        /* Locale: store language and country so typeFor only resolves a chunk
         * whose locale applies to the device, and rank a country-qualified
         * chunk above a language-only one (en_US over en). */
        unpackCode(cfg + 8, 'a', t->language);
        unpackCode(cfg + 10, '0', t->country);
        if (t->language[0]) spec++;
        if (t->country[0]) spec++;
    }
    if (size > 14 && (cfg[12] || cfg[13])) {
        spec++;                                                             /* orientation */
        t->orientation = cfg[12];
    }
    if (size > 16) {
        t->density = rd16(cfg + 14);
        /* Density is a tie-breaker among equally-qualified chunks, not a
         * qualifier that outranks orientation or locale. */
    }
    if (size > 20 && (cfg[16] || cfg[17] || cfg[18] || cfg[19])) spec++;     /* input */
    if (size > 24 && (rd16(cfg + 20) || rd16(cfg + 22))) spec++;             /* screen size */
    if (size > 28) {
        t->sdkVersion = rd16(cfg + 24);
        if (t->sdkVersion) spec++;                                           /* sdk version */
    }
    t->spec = spec;
}

/* Split "de_DE" / "de-DE" / "de" into the lowercase language and uppercase
 * country typeFor matches against. A language without a region matches only
 * language-qualified chunks; a full locale matches its region too. */
static void setLocaleString(ApakRes *r, const char *loc) {
    const char *u;
    size_t i, n = 0;
    r->language[0] = r->country[0] = 0;
    if (!loc || !*loc) return;
    u = strchr(loc, '_');
    if (!u) u = strchr(loc, '-');
    if (u) {
        n = (size_t)(u - loc);
        if (n > 3) n = 3;
        for (i = 0; i < n; i++) r->language[i] = (char)tolower((unsigned char)loc[i]);
        r->language[n] = 0;
        {
            const char *p = u + 1;
            size_t k = 0;
            while (p[k] && p[k] != '_' && p[k] != '-' && k < 3) {
                r->country[k] = (char)toupper((unsigned char)p[k]);
                k++;
            }
            r->country[k] = 0;
        }
    } else {
        for (i = 0; loc[i] && i < 3; i++) r->language[i] = (char)tolower((unsigned char)loc[i]);
        r->language[i] = 0;
    }
}

ApakRes *apak_resOpen(const void *arsc, size_t len, char *err, size_t cap) {
    const uint8_t *b = (const uint8_t *)arsc;
    uint32_t headerSize, total, off;
    ApakRes *r;

    if (!b || len < 12) {
        if (err && cap) snprintf(err, cap, "resource table is shorter than its header");
        return NULL;
    }
    if (rd16(b) != RES_TABLE) {
        if (err && cap) snprintf(err, cap, "not a resource table (type 0x%04x)", rd16(b));
        return NULL;
    }
    headerSize = rd16(b + 2);
    total = rd32(b + 4);
    if (headerSize < 12 || total < headerSize || total > len) {
        if (err && cap) snprintf(err, cap, "resource table header is wrong");
        return NULL;
    }
    r = (ApakRes *)calloc(1, sizeof *r);
    if (!r) {
        if (err && cap) snprintf(err, cap, "out of memory for the resource table");
        return NULL;
    }
    r->base = b;
    r->len = total;
    r->sdkVersion = RES_DEFAULT_SDK;
    r->dpi = RES_DEFAULT_DPI;
    {
        char loc[32];
        apak_deviceLocale(loc, sizeof loc);
        setLocaleString(r, loc);
    }

    off = headerSize;
    if (poolInit(&r->global, b + off, total - off, err, cap) != 0) {
        apak_resClose(r);
        return NULL;
    }
    off += r->global.size;

    while (off + 8 <= total) {
        const uint8_t *chunk = b + off;
        uint16_t type = rd16(chunk);
        uint32_t csize = rd32(chunk + 4);
        if (csize < 8 || off + csize > total) break;
        if (type == RES_TABLE_PACKAGE && r->npkgs < MAX_PACKAGES) {
            Pkg *p = &r->pkgs[r->npkgs];
            uint32_t phs = rd16(chunk + 2);
            uint32_t typeStr, keyStr;
            if (phs < 288 || csize < 288) {
                off += csize;
                continue;
            }
            p->id = rd32(chunk + 8);
            {
                /* The package name is a 128-character UTF-16LE string at
                 * chunk+12; keep its ASCII/UTF-8 form for Resources names. */
                int ci, co = 0;
                for (ci = 0; ci < 128 && co + 1 < (int)sizeof p->name; ci++) {
                    uint16_t ch = rd16(chunk + 12 + 2 * ci);
                    if (!ch) break;
                    if (ch < 0x80) p->name[co++] = (char)ch;
                    else if (ch < 0x800 && co + 2 < (int)sizeof p->name) {
                        p->name[co++] = (char)(0xc0 | (ch >> 6));
                        p->name[co++] = (char)(0x80 | (ch & 0x3f));
                    } else if (co + 3 < (int)sizeof p->name) {
                        p->name[co++] = (char)(0xe0 | (ch >> 12));
                        p->name[co++] = (char)(0x80 | ((ch >> 6) & 0x3f));
                        p->name[co++] = (char)(0x80 | (ch & 0x3f));
                    }
                }
                p->name[co] = 0;
            }
            typeStr = rd32(chunk + 268);
            keyStr = rd32(chunk + 276);
            if (typeStr < csize && poolInit(&p->types, chunk + typeStr, csize - typeStr, NULL, 0) == 0 &&
                keyStr < csize && poolInit(&p->keys, chunk + keyStr, csize - keyStr, NULL, 0) == 0) {
                uint32_t inner = phs;
                r->npkgs++;
                while (inner + 8 <= csize) {
                    const uint8_t *ic = chunk + inner;
                    uint16_t it = rd16(ic);
                    uint32_t isz = rd32(ic + 4);
                    if (isz < 8 || inner + isz > csize) break;
                    if (it == RES_TABLE_TYPE && isz >= 20 + 4) {
                        uint32_t ihs = rd16(ic + 2);
                        uint8_t tid = ic[8];
                        const uint8_t *cfg = ic + 20;
                        if (ihs >= 20 && ihs <= isz && (r->ntypes < r->captypes || growTypes(r) == 0)) {
                            TypeChunk *t = &r->types[r->ntypes];
                            char nm[MAX_TYPE_NAME];
                            /* Keep every configuration of a type: which one
                             * supplies a given entry is decided when the id is
                             * resolved (see typeFor). aapt2, for one, writes
                             * an empty default res/layout/X next to the real
                             * res/layout-v1/X. */
                            memset(t, 0, sizeof *t);
                            t->pkg = p->id;
                            t->typeId = tid;
                            t->chunk = ic;
                            t->headerSize = ihs;
                            configSpecs(cfg, isz - 20, t);
                            if (poolString(&p->types, (uint32_t)(tid - 1), nm, sizeof nm) == 0)
                                snprintf(r->typeNames[r->ntypes], MAX_TYPE_NAME, "%s", nm);
                            else
                                snprintf(r->typeNames[r->ntypes], MAX_TYPE_NAME, "type%d", tid);
                            r->ntypes++;
                        }
                    }
                    inner += isz;
                }
                (void)inner;
            }
        }
        off += csize;
    }
    if (r->npkgs == 0 && err && cap) snprintf(err, cap, "resource table has no package");
    return r;
}

void apak_resClose(ApakRes *r) {
    if (!r) return;
    free(r->types);
    free(r->typeNames);
    free(r);
}

void apak_resSetConfig(ApakRes *r, int sdkVersion, int dpi) {
    if (!r) return;
    if (sdkVersion > 0) r->sdkVersion = sdkVersion;
    if (dpi > 0) r->dpi = dpi;
}

void apak_resSetOrientation(ApakRes *r, int orientation) {
    if (!r) return;
    r->orientation = orientation;
}

void apak_resSetLocale(ApakRes *r, const char *locale) {
    char loc[32];
    if (!r) return;
    if (locale && *locale && apak_deviceNormalizeLocale(locale, loc, sizeof loc)) setLocaleString(r, loc);
    else if (locale && *locale) setLocaleString(r, "en_US");
    else {
        apak_deviceLocale(loc, sizeof loc);
        setLocaleString(r, loc);
    }
}

static int entryValue(const ApakRes *r, const TypeChunk *t, uint32_t entry, uint8_t *type, uint32_t *data);

/* The chunk that supplies one entry of a type. aapt2 emits, next to a
 * resource's default configuration, a qualified copy of it (res/layout-v1) that
 * holds the real content while the default one is an empty stub, so the most
 * specific configuration that applies to this device and actually has the entry
 * wins; failing that the most specific applicable configuration, which lets the
 * caller report the entry as missing. */
static const TypeChunk *typeFor(const ApakRes *r, uint32_t pkg, uint8_t typeId, uint32_t entry) {
    const TypeChunk *best = NULL, *applicable = NULL;
    int bestScore = -1, appScore = -1;
    for (int i = 0; i < r->ntypes; i++) {
        const TypeChunk *t = &r->types[i];
        uint8_t type;
        uint32_t data;
        int score;
        if (t->pkg != pkg || t->typeId != typeId) continue;
        if (t->sdkVersion > r->sdkVersion) continue;
        if (t->orientation && r->orientation && t->orientation != r->orientation) continue;
        /* A locale-qualified chunk applies only when its language (and its
         * country, when it names one) is the device's locale: a German
         * string must not win on an English device merely for being more
         * qualified than the default configuration. */
        if (t->language[0] && strcmp(t->language, r->language) != 0) continue;
        if (t->country[0] && strcmp(t->country, r->country) != 0) continue;
        /* Density: an exact match wins; when the APK has no chunk for the
         * device's density (a 213-dpi TV panel against mdpi/hdpi/xhdpi PNGs),
         * the nearest chunk applies instead of dropping the resource. Until
         * this, a drawable that only existed in density bags answered "not a
         * drawable file" and SearchOrbView's icon came out 1x1. */
        if (t->density && r->dpi > 0) {
            int dd = (int)t->density - r->dpi;
            if (dd < 0) dd = -dd;
            if (dd > 999) dd = 999;
            score = t->spec * 1000 + (1000 - dd);
        } else {
            score = t->spec * 1000 + (t->density ? 1000 : 500);
        }
        if (score > appScore) { appScore = score; applicable = t; }
        if (entryValue(r, t, entry, &type, &data) == -1) continue;
        if (score > bestScore) { bestScore = score; best = t; }
    }
    return best ? best : applicable;
}

/* The simple value of one entry. Returns 0 on success; a complex entry (a
 * style) has no single value and returns non-zero. */
static int entryValue(const ApakRes *r, const TypeChunk *t, uint32_t entry, uint8_t *type, uint32_t *data) {
    const uint8_t *chunk = t->chunk;
    uint32_t size = rd32(chunk + 4);
    uint32_t entryCount = rd32(chunk + 12);
    uint32_t entriesStart = rd32(chunk + 16);
    const uint8_t *e;
    uint16_t flags;

    if (!t->headerSize || t->headerSize > size || entryCount > (size - t->headerSize) / 4u) return -1;
    if (entry >= entryCount) return -1;
    if (t->headerSize + 4u * entry + 4u > size) return -1;
    {
        uint32_t rel = rd32(chunk + t->headerSize + 4u * entry);
        if (rel == 0xffffffffu) return -1;
        if (entriesStart > size || rel > size - entriesStart) return -1;
        if (size - entriesStart - rel < 8) return -1;
        e = chunk + entriesStart + rel;
    }
    flags = rd16(e + 2);
    if (flags & 0x0001) return -2; /* complex: a style, not a single value */
    if (size - entriesStart - (uint32_t)(e - (chunk + entriesStart)) < 16) return -1;
    if (rd16(e + 8) < 8) return -1;
    *type = e[11];
    *data = rd32(e + 12);
    return 0;
}

int apak_resIsRef(uint32_t raw) { return ((raw >> 24) & 0xff) == TYPE_REFERENCE; }

/* Framework android.R.color values (0x0106xxxx): the APK's own table never
 * holds them. These are the platform's public color values; the Material 3
 * system palette is included because modern themes name those colors. */
static int frameworkColor(uint32_t id, uint32_t *out) {
    static const struct { uint32_t id, argb; } colors[] = {
        {0x01060000u, 0xffaaaaaau}, /* darker_gray */
        {0x01060001u, 0xffffffffu}, /* primary_text_dark */
        {0x01060002u, 0xffffffffu}, {0x01060003u, 0xff000000u}, /* primary_text_light */
        {0x01060004u, 0xff000000u}, {0x01060005u, 0xb3ffffffu}, /* secondary_text_dark */
        {0x01060006u, 0xb3ffffffu}, {0x01060007u, 0xb3000000u}, /* secondary_text_light */
        {0x01060008u, 0xb3000000u}, {0x01060009u, 0xffffffffu}, /* tab_indicator_text */
        {0x0106000au, 0xffffffffu}, /* widget_edittext_dark */
        {0x0106000bu, 0xffffffffu}, /* white */
        {0x0106000cu, 0xff000000u}, /* black */
        {0x0106000du, 0x00000000u}, /* transparent */
        {0x0106000eu, 0xff000000u}, /* background_dark */
        {0x0106000fu, 0xffffffffu}, /* background_light */
        {0x01060010u, 0x80ffffffu}, {0x01060011u, 0x80000000u}, /* tertiary text */
        {0x01060012u, 0xff33b5e5u}, {0x01060013u, 0xff0099ccu}, /* holo blue */
        {0x01060014u, 0xff99cc00u}, {0x01060015u, 0xff669900u}, /* holo green */
        {0x01060016u, 0xffff4444u}, {0x01060017u, 0xffcc0000u}, /* holo red */
        {0x01060018u, 0xffffbb33u}, {0x01060019u, 0xffff8800u}, /* holo orange */
        {0x0106001au, 0xffaa66ccu}, {0x0106001bu, 0xff00ddffu}, /* holo purple/bright blue */
        {0x0106001cu, 0x00000000u}, /* system_notification_accent_color */
        /* Material 3 system palette: neutral1, neutral2, accent1, accent2, accent3. */
        {0x0106001du, 0xffffffffu}, {0x0106001eu, 0xfffefbffu}, {0x0106001fu, 0xfff1f0f7u},
        {0x01060020u, 0xffe2e2e9u}, {0x01060021u, 0xffc6c6cdu}, {0x01060022u, 0xffababb1u},
        {0x01060023u, 0xff909097u}, {0x01060024u, 0xff76777du}, {0x01060025u, 0xff5d5e64u},
        {0x01060026u, 0xff45464cu}, {0x01060027u, 0xff2f3036u}, {0x01060028u, 0xff1a1b20u},
        {0x01060029u, 0xff000000u},
        {0x0106002au, 0xffffffffu}, {0x0106002bu, 0xfffefbffu}, {0x0106002cu, 0xfff0f0fau},
        {0x0106002du, 0xffe1e2ecu}, {0x0106002eu, 0xffc5c6d0u}, {0x0106002fu, 0xffa9abb4u},
        {0x01060030u, 0xff8f9099u}, {0x01060031u, 0xff757780u}, {0x01060032u, 0xff5c5e67u},
        {0x01060033u, 0xff44464fu}, {0x01060034u, 0xff2e3038u}, {0x01060035u, 0xff191b23u},
        {0x01060036u, 0xff000000u},
        {0x01060037u, 0xffffffffu}, {0x01060038u, 0xfffefbffu}, {0x01060039u, 0xffeeefffu},
        {0x0106003au, 0xffd9e2ffu}, {0x0106003bu, 0xffb0c6ffu}, {0x0106003cu, 0xff94aae4u},
        {0x0106003du, 0xff7a90c8u}, {0x0106003eu, 0xff6076acu}, {0x0106003fu, 0xff475d92u},
        {0x01060040u, 0xff2f4578u}, {0x01060041u, 0xff152e60u}, {0x01060042u, 0xff001945u},
        {0x01060043u, 0xff000000u},
        {0x01060044u, 0xffffffffu}, {0x01060045u, 0xfffefbffu}, {0x01060046u, 0xffeef0ffu},
        {0x01060047u, 0xffdce2f9u}, {0x01060048u, 0xffc0c6dcu}, {0x01060049u, 0xffa4abc1u},
        {0x0106004au, 0xff8a90a5u}, {0x0106004bu, 0xff70778bu}, {0x0106004cu, 0xff575e71u},
        {0x0106004du, 0xff404659u}, {0x0106004eu, 0xff2a3042u}, {0x0106004fu, 0xff151b2cu},
        {0x01060050u, 0xff000000u},
        {0x01060051u, 0xffffffffu}, {0x01060052u, 0xfffffbfu}, {0x01060053u, 0xffffebfau},
        {0x01060054u, 0xfffdd7fau}, {0x01060055u, 0xffe0bbddu}, {0x01060056u, 0xffc3a0c1u},
        {0x01060057u, 0xffa886a6u}, {0x01060058u, 0xff8c6d8cu}, {0x01060059u, 0xff725572u},
        {0x0106005au, 0xff593d59u}, {0x0106005bu, 0xff412742u}, {0x0106005cu, 0xff2a122cu},
        {0x0106005du, 0xff000000u},
    };
    int i;
    for (i = 0; i < (int)(sizeof colors / sizeof colors[0]); i++)
        if (colors[i].id == id) { *out = colors[i].argb; return 1; }
    return 0;
}

static int decodeRaw(ApakRes *r, uint8_t type, uint32_t data, ApakResValue *out, int hops, uint32_t guard) {
    if (!r || !out) return -1;
    if (type == TYPE_REFERENCE) {
        uint32_t id = data;
        const TypeChunk *t;
        uint8_t t2;
        uint32_t d2;
        if (++hops > MAX_REF_HOPS) return -2;
        if (id == guard) {
            /* A self-reference: how aapt marks an `id` resource. It has no
             * value of its own; hand the reference back rather than looping. */
            out->type = type;
            out->data = data;
            out->fromString = 0;
            out->str[0] = '\0';
            return 0;
        }
        t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xff), id & 0xffffu);
        if (!t) {
            /* Framework resources are not in the APK table. Resolve the
             * platform's public color values instead of turning every color
             * (white, black, transparent, Material colors) into one gray. */
            if ((id >> 24) == 0x01 && ((id >> 16) & 0xff) == 0x06) {
                uint32_t argb;
                if (frameworkColor(id, &argb) || id == 0x0106000bu) {
                    out->type = TYPE_INT_COLOR_ARGB8;
                    out->data = argb;
                    out->fromString = 0;
                    out->str[0] = '\0';
                    return 0;
                }
                out->type = TYPE_INT_COLOR_ARGB8;
                out->data = 0xff8a8a8au;
                out->fromString = 0;
                out->str[0] = '\0';
                return 0;
            }
            return -1;
        }
        if (entryValue(r, t, id & 0xffffu, &t2, &d2) != 0) return -1;
        return decodeRaw(r, t2, d2, out, hops, guard ? guard : id);
    }
    out->type = type;
    out->data = data;
    out->fromString = 0;
    out->str[0] = '\0';
    if (type == TYPE_STRING && r->global.count) {
        if (poolString(&r->global, data, out->str, sizeof out->str) == 0) out->fromString = 1;
        else return -1;
    }
    return 0;
}

int apak_resDecode(ApakRes *r, uint32_t type, uint32_t data, ApakResValue *out) {
    return decodeRaw(r, (uint8_t)type, data, out, 0, 0);
}

int apak_resValue(ApakRes *r, uint32_t id, ApakResValue *out) {
    const TypeChunk *t;
    uint8_t type;
    uint32_t data;
    if (!r || !out) return -1;
    t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xff), id & 0xffffu);
    if (!t) return -1;
    if (entryValue(r, t, id & 0xffffu, &type, &data) != 0) return -1;
    return decodeRaw(r, type, data, out, 0, id);
}

int apak_resString(ApakRes *r, uint32_t id, char *out, size_t cap) {
    ApakResValue v;
    if (!out || !cap) return -1;
    out[0] = '\0';
    if (apak_resValue(r, id, &v) != 0) return -1;
    if (v.type != TYPE_STRING || !v.fromString) return -1;
    snprintf(out, cap, "%s", v.str);
    return 0;
}

/* The map items of a complex entry (an array or a style): the entry header,
 * its item count, and where the items start. A simple value is not a map. */
static int entryMap(const ApakRes *r, const TypeChunk *t, uint32_t entry,
                    const uint8_t **maps, uint32_t *count) {
    const uint8_t *chunk = t->chunk;
    uint32_t size = rd32(chunk + 4);
    uint32_t entryCount = rd32(chunk + 12);
    uint32_t entriesStart = rd32(chunk + 16);
    const uint8_t *e;
    uint16_t flags;
    uint32_t rel, avail, n;

    if (!t->headerSize || t->headerSize > size || entryCount > (size - t->headerSize) / 4u) return -1;
    if (entry >= entryCount) return -1;
    if (t->headerSize + 4u * entry + 4u > size) return -1;
    rel = rd32(chunk + t->headerSize + 4u * entry);
    if (rel == 0xffffffffu) return -1;
    if (entriesStart > size || rel > size - entriesStart) return -1;
    avail = size - entriesStart - rel;
    if (avail < 16) return -1;
    e = chunk + entriesStart + rel;
    flags = rd16(e + 2);
    if (!(flags & 0x0001)) return -1;      /* simple value, not a map */
    /* ResTable_map_entry: the base entry (8 bytes), the parent reference (4),
     * then the item count. The items themselves follow the 16-byte header, each
     * a ResTable_map of a 4-byte name reference and an 8-byte Res_value. */
    n = rd32(e + 12);
    if (avail < 16 || n > (avail - 16u) / 12u) return -1;
    *maps = e + 16;
    *count = n;
    return 0;
}

/* entryMap plus the bag's parent style, which is what a style inherits from
 * (e+8 in the map entry; 0 when the style has no parent). */
static int entryBag(const ApakRes *r, const TypeChunk *t, uint32_t entry, const uint8_t **maps,
                    uint32_t *count, uint32_t *parent) {
    const uint8_t *chunk = t->chunk;
    uint32_t size = rd32(chunk + 4);
    uint32_t entryCount = rd32(chunk + 12);
    uint32_t entriesStart = rd32(chunk + 16);
    const uint8_t *e;
    uint16_t flags;
    uint32_t rel, avail, n;

    if (!t->headerSize || t->headerSize > size || entryCount > (size - t->headerSize) / 4u) return -1;
    if (entry >= entryCount) return -1;
    if (t->headerSize + 4u * entry + 4u > size) return -1;
    rel = rd32(chunk + t->headerSize + 4u * entry);
    if (rel == 0xffffffffu) return -1;
    if (entriesStart > size || rel > size - entriesStart) return -1;
    avail = size - entriesStart - rel;
    if (avail < 16) return -1;
    e = chunk + entriesStart + rel;
    flags = rd16(e + 2);
    if (!(flags & 0x0001)) return -1;      /* simple value, not a bag */
    n = rd32(e + 12);
    if (avail < 16 || n > (avail - 16u) / 12u) return -1;
    *maps = e + 16;
    *count = n;
    *parent = rd32(e + 8);
    return 0;
}

/* The deepest a style chain may be before the table is judged malformed. Real
 * AppCompat chains reach nine or ten; 64 leaves room and cannot loop. */
#define APAK_STYLE_MAX_HOPS 64

/* Every style in the table that sets `attrId`, with its value and parent. This
 * answers the question a chain walk cannot: whether a style that sets the
 * attribute exists at all but is not on the parent path the walk follows.
 * Driven by ANDROIDPAK_THEME_SCAN=<hex attr id> while diagnosing a theme. */
static void styleScanAttr(const ApakRes *r, uint32_t attrId) {
    int i;
    for (i = 0; i < r->ntypes; i++) {
        const TypeChunk *t = &r->types[i];
        uint32_t entryCount = rd32(t->chunk + 12), e;
        if (entryCount > 100000u) continue;
        for (e = 0; e < entryCount; e++) {
            const uint8_t *maps;
            uint32_t n = 0, parent = 0, k;
            if (entryBag(r, t, e, &maps, &n, &parent) != 0) continue;
            for (k = 0; k < n; k++) {
                const uint8_t *v;
                if (rd32(maps + 12u * k) != attrId) continue;
                v = maps + 12u * k + 4u;
                fprintf(stderr,
                        "[androidrt][style-scan] style 0x%02x%02x%04x sets attr 0x%08x type 0x%02x data "
                        "0x%08x parent 0x%08x\n",
                        t->pkg, t->typeId, e, attrId, v[3], rd32(v + 4), parent);
            }
        }
    }
}

static int styleValueImpl(ApakRes *r, uint32_t styleId, uint32_t attrId, ApakResValue *out, int resolve) {
    uint32_t id = styleId;
    int hops;
    int trace = 0;
    if (!r || !out || !styleId) return -1;
    {
        /* ANDROIDPAK_THEME_DEBUG also traces this walk, because a style chain
         * that stops short is invisible otherwise: the caller only ever sees the
         * miss and substitutes a default. */
        static int tried;
        static int on;
        if (!tried) {
            const char *e = getenv("ANDROIDPAK_THEME_DEBUG");
            on = e && *e && *e != '0';
            tried = 1;
        }
        trace = on;
    }
    if (trace) {
        /* A one-off dump of every style that sets this attribute, so a chain
         * that walks past it can be told apart from a table without it. */
        static uint32_t scanned[8];
        static int nscanned;
        int already = 0, k;
        for (k = 0; k < nscanned; k++)
            if (scanned[k] == attrId) already = 1;
        {
            const char *want = getenv("ANDROIDPAK_THEME_SCAN");
            uint32_t wantId = want && *want ? (uint32_t)strtoul(want, NULL, 16) : 0;
            int doScan = wantId ? (attrId == wantId && !already) : (!already && nscanned < 8);
            if (doScan) {
                if (nscanned < 8) scanned[nscanned++] = attrId;
                styleScanAttr(r, attrId);
            }
        }
    }
    /* A style chain is walked to its end, not for a fixed number of hops: an
     * AppCompat theme is nine styles deep (Theme.<app> -> Theme.AppCompat.Light
     * -> Base.Theme.AppCompat.Light -> ... -> Platform.AppCompat.Light), so a
     * short walk answers "the theme does not set this" for attributes the app
     * really does set, and every reader of that answer falls back to a default
     * (this is how ?attr/windowActionBar read as androidx's own default and made
     * androidx build an action bar the app then refused). The bound only stops a
     * malformed table from looping; a repeat means the chain cycles. */
    for (hops = 0; hops < APAK_STYLE_MAX_HOPS && id; hops++) {
        const TypeChunk *t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xffff), id & 0xffffu);
        const uint8_t *maps;
        uint32_t n = 0, parent = 0, i;
        if (!t) {
            if (trace)
                fprintf(stderr,
                        "[androidrt][style] attr 0x%08x from style 0x%08x: hop %d style 0x%08x is not "
                        "in this APK's table, so the walk stops here\n",
                        attrId, styleId, hops, id);
            return -1;
        }
        if (entryBag(r, t, id & 0xffffu, &maps, &n, &parent) != 0) {
            if (trace)
                fprintf(stderr, "[androidrt][style] attr 0x%08x from style 0x%08x: hop %d style 0x%08x is not a bag\n",
                        attrId, styleId, hops, id);
            return -1;
        }
        for (i = 0; i < n; i++) {
            const uint8_t *v = maps + 12u * i + 4u;   /* past the attribute id */
            if (rd32(maps + 12u * i) != attrId) continue;
            if (rd16(v) < 8) return -1;
            if (trace)
                fprintf(stderr, "[androidrt][style] attr 0x%08x from style 0x%08x: hit at hop %d style 0x%08x type 0x%02x data 0x%08x\n",
                        attrId, styleId, hops, id, v[3], rd32(v + 4));
            if (!resolve && (v[3] == TYPE_REFERENCE || v[3] == 0x02)) {
                out->type = v[3];
                out->data = rd32(v + 4);
                out->fromString = 0;
                out->str[0] = '\0';
                return 0;
            }
            {
                int rc = decodeRaw(r, v[3], rd32(v + 4), out, 0, id);
                if (rc == 0) return 0;
                /* A reference to a style bag (a theme item such as
                 * ?attr/browseTitleViewStyle -> @style/Widget.Leanback.TitleView)
                 * is not a simple value and cannot be dereferenced here. Keep
                 * the reference itself; callers that expect a style id need it. */
                if (v[3] == TYPE_REFERENCE || v[3] == 0x02) {
                    out->type = v[3];
                    out->data = rd32(v + 4);
                    out->fromString = 0;
                    out->str[0] = '\0';
                    return 0;
                }
                return rc;
            }
        }
        if (trace)
            fprintf(stderr, "[androidrt][style] attr 0x%08x from style 0x%08x: hop %d style 0x%08x sets %u items, none of them it, parent 0x%08x\n",
                    attrId, styleId, hops, id, n, parent);
        if (parent == id) return -1;          /* a style that is its own parent */
        id = parent;
    }
    return -1;
}

int apak_styleValue(ApakRes *r, uint32_t styleId, uint32_t attrId, ApakResValue *out) {
    return styleValueImpl(r, styleId, attrId, out, 1);
}

int apak_styleRawValue(ApakRes *r, uint32_t styleId, uint32_t attrId, ApakResValue *out) {
    return styleValueImpl(r, styleId, attrId, out, 0);
}

int apak_styleEnd(ApakRes *r, uint32_t styleId, uint32_t *out) {
    uint32_t id = styleId;
    int hops;
    if (!r || !out) return -1;
    *out = 0;
    if (!styleId) return 0;
    for (hops = 0; hops < 32; hops++) {
        const TypeChunk *t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xffff), id & 0xffffu);
        const uint8_t *maps;
        uint32_t n = 0, parent = 0;
        if (!t) {          /* this table has no such style: a framework one */
            *out = id;
            return 0;
        }
        if (entryBag(r, t, id & 0xffffu, &maps, &n, &parent) != 0) return -1;
        if (!parent) return 0;
        id = parent;
    }
    return -1;
}

int apak_resArrayCount(ApakRes *r, uint32_t id) {
    const TypeChunk *t;
    const uint8_t *maps;
    uint32_t n;
    if (!r) return -1;
    t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xffff), id & 0xffffu);
    if (!t) return -1;
    if (entryMap(r, t, id & 0xffffu, &maps, &n) != 0) return -1;
    return (int)n;
}

int apak_resArrayString(ApakRes *r, uint32_t id, int index, char *out, size_t cap) {
    const TypeChunk *t;
    const uint8_t *maps;
    uint32_t n;
    ApakResValue v;
    if (!r || !out || !cap || index < 0) return -1;
    out[0] = '\0';
    t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xffff), id & 0xffffu);
    if (!t) return -1;
    if (entryMap(r, t, id & 0xffffu, &maps, &n) != 0 || (uint32_t)index >= n) return -1;
    {
        const uint8_t *item = maps + 12u * (uint32_t)index + 4u;  /* past the name reference */
        if (rd16(item) < 8) return -1;
        if (decodeRaw(r, item[3], rd32(item + 4), &v, 0, id) != 0) return -1;
    }
    if (v.type != TYPE_STRING || !v.fromString) return -1;
    snprintf(out, cap, "%s", v.str);
    return 0;
}

/* One item of an array resource, whatever its type: what getIntArray reads and
 * what a typed array of colours or ids holds. 0 on success. */
int apak_resArrayItem(ApakRes *r, uint32_t id, int index, ApakResValue *out) {
    const TypeChunk *t;
    const uint8_t *maps;
    uint32_t n;
    if (!r || !out || index < 0) return -1;
    memset(out, 0, sizeof *out);
    t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xffff), id & 0xffffu);
    if (!t) return -1;
    if (entryMap(r, t, id & 0xffffu, &maps, &n) != 0 || (uint32_t)index >= n) return -1;
    {
        const uint8_t *item = maps + 12u * (uint32_t)index + 4u;
        if (rd16(item) < 8) return -1;
        return decodeRaw(r, item[3], rd32(item + 4), out, 0, id);
    }
}

int apak_resPath(ApakRes *r, uint32_t id, char *out, size_t cap) {
    ApakResValue v;
    if (!out || !cap) return -1;
    out[0] = '\0';
    if (apak_resValue(r, id, &v) != 0 || v.type != TYPE_STRING || !v.fromString) return -1;
    if (!strchr(v.str, '/')) return -1;
    snprintf(out, cap, "%s", v.str);
    return 0;
}

int apak_resDimenPx(ApakRes *r, uint32_t id, int dpi, int *out) {
    ApakResValue v;
    uint32_t unit;
    double px;
    if (!out) return -1;
    *out = 0;
    if (apak_resValue(r, id, &v) != 0) return -1;
    if (v.type != TYPE_DIMENSION) return -1;
    if (dpi <= 0) dpi = 160;
    unit = v.data & 0xfu;
    px = (double)(v.data >> 8);
    switch (unit) {
    case 0: break;                                        /* px */
    case 1: px = px * dpi / 160.0; break;                 /* dp */
    case 2: px = px * dpi / 160.0; break;                 /* sp */
    case 3: px = px * dpi / 72.0; break;                  /* pt */
    case 4: px = px * dpi; break;                         /* in */
    case 5: px = px * dpi / 25.4; break;                  /* mm */
    default: return -1;
    }
    *out = (int)(px + 0.5);
    return 0;
}

int apak_resColor(ApakRes *r, uint32_t id, uint32_t *out) {
    ApakResValue v;
    uint32_t d;
    if (!out) return -1;
    if (apak_resValue(r, id, &v) != 0) return -1;
    d = v.data;
    switch (v.type) {
    case TYPE_INT_COLOR_ARGB8: *out = d; return 0;
    case TYPE_INT_COLOR_RGB8: *out = 0xff000000u | (d & 0xffffffu); return 0;
    case TYPE_INT_COLOR_ARGB4: {
        uint32_t a = ((d >> 12) & 0xfu) * 17u, rr = ((d >> 8) & 0xfu) * 17u,
                 g = ((d >> 4) & 0xfu) * 17u, b = (d & 0xfu) * 17u;
        *out = (a << 24) | (rr << 16) | (g << 8) | b;
        return 0;
    }
    case TYPE_INT_COLOR_RGB4: {
        uint32_t rr = ((d >> 8) & 0xfu) * 17u, g = ((d >> 4) & 0xfu) * 17u, b = (d & 0xfu) * 17u;
        *out = 0xff000000u | (rr << 16) | (g << 8) | b;
        return 0;
    }
    case TYPE_INT_DEC:
    case TYPE_INT_HEX: *out = d; return 0;
    default: return -1;
    }
}

uint32_t apak_resIdOf(ApakRes *r, const char *type, const char *name) {
    int i;
    if (!r || !type || !name) return 0;
    for (i = 0; i < r->ntypes; i++) {
        const TypeChunk *t = &r->types[i];
        uint32_t entryCount, entriesStart, size, e;
        if (strcmp(r->typeNames[i], type) != 0) continue;
        size = rd32(t->chunk + 4);
        entryCount = rd32(t->chunk + 12);
        entriesStart = rd32(t->chunk + 16);
        if (t->headerSize > size || entriesStart > size) return 0;
        for (e = 0; e < entryCount && t->headerSize + 4u * e + 4u <= size; e++) {
            uint32_t rel = rd32(t->chunk + t->headerSize + 4u * e);
            const uint8_t *ep;
            char key[160];
            const Pkg *pkg = NULL;
            int k;
            if (rel == 0xffffffffu || entriesStart + rel + 8 > size) continue;
            ep = t->chunk + entriesStart + rel;
            for (k = 0; k < r->npkgs; k++)
                if (r->pkgs[k].id == t->pkg) pkg = &r->pkgs[k];
            if (!pkg) continue;
            if (poolString(&pkg->keys, rd32(ep + 4), key, sizeof key) != 0) continue;
            if (strcmp(key, name) == 0) return (t->pkg << 24) | ((uint32_t)t->typeId << 16) | e;
        }
    }
    return 0;
}

const char *apak_resTypeOf(ApakRes *r, uint32_t id) {
    const TypeChunk *t;
    if (!r) return NULL;
    t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xff), id & 0xffffu);
    if (!t) return NULL;
    return r->typeNames[t - r->types];
}

int apak_resNameParts(ApakRes *r, uint32_t id, char *pkg, size_t pcap, char *type, size_t tcap,
                      char *entry, size_t ecap) {
    const TypeChunk *t;
    const Pkg *p = NULL;
    uint32_t entryIndex, rel, size, entriesStart;
    const uint8_t *ep;
    char key[256];
    int i;
    if (!r) return -1;
    if (pkg && pcap) pkg[0] = 0;
    if (type && tcap) type[0] = 0;
    if (entry && ecap) entry[0] = 0;
    entryIndex = id & 0xffffu;
    t = typeFor(r, id >> 24, (uint8_t)((id >> 16) & 0xff), entryIndex);
    if (!t) return -1;
    for (i = 0; i < r->npkgs; i++)
        if (r->pkgs[i].id == t->pkg) { p = &r->pkgs[i]; break; }
    if (!p) return -1;
    size = rd32(t->chunk + 4);
    entriesStart = rd32(t->chunk + 16);
    if (t->headerSize + 4u * entryIndex + 4u > size) return -1;
    rel = rd32(t->chunk + t->headerSize + 4u * entryIndex);
    if (rel == 0xffffffffu || entriesStart + rel + 8 > size) return -1;
    ep = t->chunk + entriesStart + rel;
    if (poolString(&p->keys, rd32(ep + 4), key, sizeof key) != 0) return -1;
    if (pkg && pcap) snprintf(pkg, pcap, "%s", p->name);
    if (type && tcap) snprintf(type, tcap, "%s", r->typeNames[t - r->types]);
    if (entry && ecap) snprintf(entry, ecap, "%s", key);
    return 0;
}

/* ── binary XML ───────────────────────────────────────────────────── */

struct ApakXmlDoc {
    ApakXmlNode *nodes;
    int n, cap;
    int root;
};

typedef struct {
    const uint8_t *pool;
    uint32_t size;
    uint32_t count;
    uint32_t stringsStart;
    int utf8;
    StrPool sp;
    const uint8_t *map; /* resource map chunk (ids follow its header) */
    uint32_t mapHeader;
    uint32_t mapCount;
} XmlState;

static int xmlString(const XmlState *x, uint32_t idx, char *out, size_t cap) {
    return poolString(&x->sp, idx, out, cap);
}

static void docAppend(ApakXmlDoc *d, const ApakXmlNode *n, int *out) {
    if (d->n == d->cap) {
        int cap = d->cap ? d->cap * 2 : 16;
        ApakXmlNode *nn = (ApakXmlNode *)realloc(d->nodes, (size_t)cap * sizeof *nn);
        if (!nn) {
            *out = -1;
            return;
        }
        d->nodes = nn;
        d->cap = cap;
    }
    d->nodes[d->n] = *n;
    *out = d->n;
    d->n++;
}

ApakXmlDoc *apak_xmlParse(const void *data, size_t len, char *err, size_t cap) {
    const uint8_t *b = (const uint8_t *)data;
    uint32_t headerSize, total, off;
    ApakXmlDoc *d;
    XmlState x;
    int stack[64], depth = 0;

    if (!b || len < 8) {
        if (err && cap) snprintf(err, cap, "XML file is shorter than its header");
        return NULL;
    }
    if (rd16(b) == 0x0000 || rd16(b) == 0xfffe) {
        if (err && cap) snprintf(err, cap, "XML is plain text, not compiled (AXML)");
        return NULL;
    }
    if (rd16(b) != RES_XML) {
        if (err && cap) snprintf(err, cap, "not compiled XML (type 0x%04x)", rd16(b));
        return NULL;
    }
    headerSize = rd16(b + 2);
    total = rd32(b + 4);
    if (headerSize < 8 || total < headerSize || total > len) {
        if (err && cap) snprintf(err, cap, "compiled XML header is wrong");
        return NULL;
    }
    d = (ApakXmlDoc *)calloc(1, sizeof *d);
    if (!d) {
        if (err && cap) snprintf(err, cap, "out of memory for the XML tree");
        return NULL;
    }
    d->root = -1;
    memset(&x, 0, sizeof x);

    /* Pass one: find the string pool and the resource map, wherever they are
     * (aapt puts them first, but nothing requires that). */
    off = headerSize;
    while (off + 8 <= total) {
        const uint8_t *c = b + off;
        uint16_t type = rd16(c);
        uint32_t size = rd32(c + 4);
        if (size < 8 || off + size > total) break;
        if (type == RES_STRING_POOL) {
            if (poolInit(&x.sp, c, total - off, err, cap) != 0) {
                apak_xmlClose(d);
                return NULL;
            }
            x.pool = c;
            x.size = size;
            x.count = x.sp.count;
            x.stringsStart = x.sp.stringsStart;
            x.utf8 = x.sp.utf8;
        } else if (type == RES_XML_RESOURCE_MAP) {
            x.map = c;
            x.mapHeader = rd16(c + 2);
            x.mapCount = x.mapHeader <= size ? (size - x.mapHeader) / 4u : 0;
        }
        off += size;
    }
    if (!x.pool) {
        if (err && cap) snprintf(err, cap, "compiled XML has no string pool");
        apak_xmlClose(d);
        return NULL;
    }

    /* Pass two: build the element tree from the start/end events. */
    off = headerSize;
    while (off + 8 <= total) {
        const uint8_t *c = b + off;
        uint16_t type = rd16(c);
        uint16_t chs = rd16(c + 2);
        uint32_t size = rd32(c + 4);
        if (size < 8 || off + size > total) break;
        if (type == RES_XML_START && size >= chs + 20u) {
            ApakXmlNode n;
            /* ResXMLTree_attrExt follows the 16-byte node header: ns, name,
             * attributeStart, attributeSize, attributeCount, idIndex,
             * classIndex, styleIndex. */
            const uint8_t *ext = c + chs;
            uint16_t attrStart = rd16(ext + 8);
            uint16_t attrSize = rd16(ext + 10);
            uint16_t attrCount = rd16(ext + 12);
            uint32_t nameIdx = rd32(ext + 4);
            const uint8_t *ap = ext + attrStart;
            int idx;

            memset(&n, 0, sizeof n);
            n.parent = depth > 0 ? stack[depth - 1] : -1;
            n.firstChild = -1;
            n.nextSibling = -1;
            n.depth = depth;
            if (xmlString(&x, nameIdx, n.tag, sizeof n.tag) != 0) snprintf(n.tag, sizeof n.tag, "?");
            if (attrStart < 20) attrStart = 20;
            if (attrSize < 20) attrSize = 20;
            for (uint32_t a = 0; a < attrCount && n.nattrs < 24; a++) {
                const uint8_t *p = ap + (size_t)a * attrSize;
                ApakXmlAttr *at = &n.attrs[n.nattrs];
                uint32_t nsIdx, nmIdx, rawIdx;
                if ((size_t)(p - c) + 20 > size) break;
                nsIdx = rd32(p);
                nmIdx = rd32(p + 4);
                rawIdx = rd32(p + 8);
                memset(at, 0, sizeof *at);
                if (nsIdx != 0xffffffffu) xmlString(&x, nsIdx, at->ns, sizeof at->ns);
                if (xmlString(&x, nmIdx, at->name, sizeof at->name) != 0)
                    snprintf(at->name, sizeof at->name, "?");
                if (x.map && nmIdx < x.mapCount && x.mapHeader <= size)
                    at->nameId = rd32(x.map + x.mapHeader + 4u * nmIdx);
                /* Res_value: size (u16), res0 (u8), dataType (u8), data (u32) */
                at->type = p[15];
                at->data = rd32(p + 16);
                if (rawIdx != 0xffffffffu) {
                    at->raw = rawIdx;
                    xmlString(&x, rawIdx, at->str, sizeof at->str);
                }
                n.nattrs++;
            }
            if (depth < 64) {
                docAppend(d, &n, &idx);
                if (idx >= 0) {
                    if (depth == 0) d->root = idx;
                    else if (stack[depth - 1] >= 0) {
                        int parent = stack[depth - 1];
                        if (d->nodes[parent].firstChild < 0) {
                            d->nodes[parent].firstChild = idx;
                        } else {
                            int s = d->nodes[parent].firstChild;
                            while (d->nodes[s].nextSibling >= 0) s = d->nodes[s].nextSibling;
                            d->nodes[s].nextSibling = idx;
                        }
                    }
                    stack[depth++] = idx;
                }
            }
        } else if (type == RES_XML_END) {
            if (depth > 0) depth--;
        }
        off += size;
    }
    if (d->n == 0) {
        if (err && cap) snprintf(err, cap, "compiled XML has no elements");
        apak_xmlClose(d);
        return NULL;
    }
    return d;
}

void apak_xmlClose(ApakXmlDoc *d) {
    if (!d) return;
    free(d->nodes);
    free(d);
}

int apak_xmlCount(const ApakXmlDoc *d) { return d ? d->n : 0; }

const ApakXmlNode *apak_xmlAt(const ApakXmlDoc *d, int index) {
    if (!d || index < 0 || index >= d->n) return NULL;
    return &d->nodes[index];
}

int apak_xmlRoot(const ApakXmlDoc *d) { return d ? d->root : -1; }

const ApakXmlAttr *apak_xmlAttr(const ApakXmlNode *n, uint32_t id, const char *name) {
    int i;
    if (!n) return NULL;
    if (id) {
        for (i = 0; i < n->nattrs; i++)
            if (n->attrs[i].nameId == id) return &n->attrs[i];
    }
    if (name && *name) {
        for (i = 0; i < n->nattrs; i++)
            if (strcmp(n->attrs[i].name, name) == 0) return &n->attrs[i];
    }
    return NULL;
}
