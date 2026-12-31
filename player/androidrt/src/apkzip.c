/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* apkzip.c — see apkzip.h.
 *
 * The central directory is read once and reduced to an entry table plus a
 * name pool and an open-addressing hash, so AAssetManager_open on a 40k
 * entry APK is one hash probe. Nothing is ever written to the archive, and
 * an entry is never copied out: stored data is read in place, deflated data
 * is decoded by inflate.c on the way to the caller.
 *
 * The same code runs on the device and on the host smoke builds. POSIX uses
 * pread on a shared descriptor, which keeps concurrent asset reads from
 * several game threads independent without a lock; Windows has no pread, so
 * it seeks a FILE under a mutex instead.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#if defined(_WIN32)
#include <io.h>
#else
#include <unistd.h>
#endif

#include "apkzip.h"
#include "inflate.h"

#ifndef O_CLOEXEC
#define O_CLOEXEC 0
#endif

#define ZIP_MAX_ENTRIES   2000000u
#define ZIP_MAX_CD_BYTES  (256u << 20)
#define ZIP_CHUNK         (64u << 10)

/* ── inflating ──────────────────────────────────────────────── */

/* Deflate is decoded here (inflate.c), not by the firmware's zlib: nearly
 * every entry in an APK is DEFLATE, and a runtime that waits on a library the
 * device may not have shows an app only the entries its packer happened to
 * store. This is the same decoder the host smoke tests run, so a bug in it
 * cannot hide behind a different zlib on the device. */
const char *apak_zipInflateLib(void) { return "built-in"; }


struct ApakZip {
#if defined(_WIN32)
    FILE *fp;
    pthread_mutex_t lock;
#else
    int fd;
#endif
    uint64_t fileSize;
    ApakZipEntry *entries;
    size_t count;
    char *names;
    uint32_t *table; /* entry index + 1; 0 = empty */
    size_t tableMask;
    char path[1024];
};

static uint16_t rd16(const uint8_t *p) { return (uint16_t)(p[0] | (p[1] << 8)); }
static uint32_t rd32(const uint8_t *p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}
static uint64_t rd64(const uint8_t *p) { return (uint64_t)rd32(p) | ((uint64_t)rd32(p + 4) << 32); }

static uint32_t nameHash(const char *s, size_t n) {
    uint32_t h = 2166136261u;
    size_t i;
    for (i = 0; i < n; i++) {
        h ^= (uint8_t)s[i];
        h *= 16777619u;
    }
    return h;
}

long apak_zipPread(ApakZip *z, void *buf, size_t n, uint64_t offset) {
#if defined(_WIN32)
    size_t done;
    if (!z || !z->fp) return -1;
    pthread_mutex_lock(&z->lock);
    if (_fseeki64(z->fp, (long long)offset, SEEK_SET) != 0) {
        pthread_mutex_unlock(&z->lock);
        return -1;
    }
    done = fread(buf, 1, n, z->fp);
    pthread_mutex_unlock(&z->lock);
    if (done == n) return (long)done;
    return done ? (long)done : -1;
#else
    size_t done = 0;
    if (!z) return -1;
    while (done < n) {
        ssize_t r = pread(z->fd, (char *)buf + done, n - done, (off_t)(offset + done));
        if (r < 0) {
            if (errno == EINTR) continue;
            return done ? (long)done : -1;
        }
        if (r == 0) break;
        done += (size_t)r;
    }
    return (long)done;
#endif
}

int apak_zipDupFd(ApakZip *z) {
#if defined(_WIN32)
    (void)z;
    return -1; /* AAsset_openFileDescriptor has no Windows counterpart */
#else
    if (!z) return -1;
    return fcntl(z->fd, F_DUPFD_CLOEXEC, 0);
#endif
}

const char *apak_zipPath(const ApakZip *z) { return z ? z->path : ""; }
size_t apak_zipCount(const ApakZip *z) { return z ? z->count : 0; }
const ApakZipEntry *apak_zipAt(const ApakZip *z, size_t index) {
    return z && index < z->count ? &z->entries[index] : NULL;
}

const ApakZipEntry *apak_zipFind(const ApakZip *z, const char *name) {
    size_t n, slot;
    if (!z || !name || !z->table) return NULL;
    n = strlen(name);
    slot = nameHash(name, n) & z->tableMask;
    for (;;) {
        uint32_t v = z->table[slot];
        const ApakZipEntry *e;
        if (!v) return NULL;
        e = &z->entries[v - 1];
        if (e->nameLen == n && memcmp(e->name, name, n) == 0) return e;
        slot = (slot + 1) & z->tableMask;
    }
}

/* Locate the end of central directory (and its ZIP64 twin). */
static int findDirectory(ApakZip *z, uint64_t *cdOffset, uint64_t *cdSize, uint64_t *entries, char *err, size_t cap) {
    uint8_t *tail;
    size_t want = z->fileSize < 65557 ? (size_t)z->fileSize : 65557;
    long got, i;
    if (want < 22) {
        snprintf(err, cap, "too small to be a zip archive");
        return -1;
    }
    tail = (uint8_t *)malloc(want);
    if (!tail) {
        snprintf(err, cap, "out of memory");
        return -1;
    }
    got = apak_zipPread(z, tail, want, z->fileSize - want);
    if (got != (long)want) {
        free(tail);
        snprintf(err, cap, "cannot read the archive tail");
        return -1;
    }
    for (i = (long)want - 22; i >= 0; i--) {
        if (rd32(tail + i) != 0x06054b50u) continue;
        *entries = rd16(tail + i + 10);
        *cdSize = rd32(tail + i + 12);
        *cdOffset = rd32(tail + i + 16);
        if ((*entries == 0xffffu || *cdSize == 0xffffffffu || *cdOffset == 0xffffffffu) && i >= 20 &&
            rd32(tail + i - 20) == 0x07064b50u) {
            uint8_t e64[56];
            uint64_t at = rd64(tail + i - 20 + 8);
            if (apak_zipPread(z, e64, sizeof e64, at) != (long)sizeof e64 || rd32(e64) != 0x06064b50u) {
                free(tail);
                snprintf(err, cap, "broken ZIP64 end of central directory");
                return -1;
            }
            *entries = rd64(e64 + 32);
            *cdSize = rd64(e64 + 40);
            *cdOffset = rd64(e64 + 48);
        }
        free(tail);
        if (*cdOffset > z->fileSize || *cdSize > z->fileSize - *cdOffset) {
            snprintf(err, cap, "central directory outside the file");
            return -1;
        }
        return 0;
    }
    free(tail);
    snprintf(err, cap, "no end of central directory record (not a zip/APK?)");
    return -1;
}

static int indexDirectory(ApakZip *z, const uint8_t *cd, uint64_t cdSize, uint64_t declared, char *err, size_t cap) {
    uint64_t pos = 0, poolBytes = 0;
    size_t n = 0, i, cap2;
    char *pool;
    /* pass 1: count and size the name pool */
    while (pos + 46 <= cdSize && rd32(cd + pos) == 0x02014b50u) {
        uint16_t nl = rd16(cd + pos + 28), xl = rd16(cd + pos + 30), cl = rd16(cd + pos + 32);
        if (pos + 46 + nl + xl + cl > cdSize) break;
        poolBytes += (uint64_t)nl + 1;
        n++;
        if (n > ZIP_MAX_ENTRIES) {
            snprintf(err, cap, "more than %u entries", ZIP_MAX_ENTRIES);
            return -1;
        }
        pos += 46u + nl + xl + cl;
    }
    if (n == 0 && declared != 0) {
        snprintf(err, cap, "unreadable central directory");
        return -1;
    }
    z->entries = (ApakZipEntry *)calloc(n ? n : 1, sizeof *z->entries);
    z->names = (char *)malloc(poolBytes ? (size_t)poolBytes : 1);
    for (cap2 = 16; cap2 < n * 2; cap2 <<= 1) {
    }
    z->table = (uint32_t *)calloc(cap2, sizeof *z->table);
    if (!z->entries || !z->names || !z->table) {
        snprintf(err, cap, "out of memory indexing %zu entries", n);
        return -1;
    }
    z->tableMask = cap2 - 1;
    pool = z->names;
    pos = 0;
    for (i = 0; i < n; i++) {
        const uint8_t *h = cd + pos;
        ApakZipEntry *e = &z->entries[i];
        uint16_t nl = rd16(h + 28), xl = rd16(h + 30), cl = rd16(h + 32);
        uint64_t comp = rd32(h + 20), size = rd32(h + 24), local = rd32(h + 42);
        const uint8_t *x = h + 46 + nl, *xend = x + xl;
        size_t slot;
        /* ZIP64 extended information: only the fields saturated above */
        while (x + 4 <= xend) {
            uint16_t id = rd16(x), len = rd16(x + 2);
            const uint8_t *p = x + 4;
            if (p + len > xend) break;
            if (id == 0x0001) {
                const uint8_t *q = p, *qend = p + len;
                if (size == 0xffffffffu && q + 8 <= qend) {
                    size = rd64(q);
                    q += 8;
                }
                if (comp == 0xffffffffu && q + 8 <= qend) {
                    comp = rd64(q);
                    q += 8;
                }
                if (local == 0xffffffffu && q + 8 <= qend) local = rd64(q);
            }
            x = p + len;
        }
        memcpy(pool, h + 46, nl);
        pool[nl] = '\0';
        e->name = pool;
        e->nameLen = nl;
        e->method = rd16(h + 10);
        e->flags = rd16(h + 8);
        e->compSize = comp;
        e->size = size;
        e->localOffset = local;
        pool += nl + 1;
        slot = nameHash(e->name, nl) & z->tableMask;
        while (z->table[slot]) slot = (slot + 1) & z->tableMask;
        z->table[slot] = (uint32_t)(i + 1);
        pos += 46u + nl + xl + cl;
    }
    z->count = n;
    return 0;
}

ApakZip *apak_zipOpen(const char *path, char *err, size_t cap) {
    ApakZip *z;
#if !defined(_WIN32)
    struct stat st;
#endif
    uint64_t cdOffset = 0, cdSize = 0, entries = 0;
    uint8_t *cd;
    char localErr[160];
    if (!err || !cap) {
        err = localErr;
        cap = sizeof localErr;
    }
    err[0] = '\0';
    if (!path || !*path) {
        snprintf(err, cap, "no path");
        return NULL;
    }
    z = (ApakZip *)calloc(1, sizeof *z);
    if (!z) {
        snprintf(err, cap, "out of memory");
        return NULL;
    }
    snprintf(z->path, sizeof z->path, "%s", path);
#if defined(_WIN32)
    z->fp = fopen(path, "rb");
    if (!z->fp) {
        snprintf(err, cap, "%s", strerror(errno));
        free(z);
        return NULL;
    }
    pthread_mutex_init(&z->lock, NULL);
    if (_fseeki64(z->fp, 0, SEEK_END) != 0) {
        snprintf(err, cap, "cannot seek in the archive");
        apak_zipClose(z);
        return NULL;
    }
    z->fileSize = (uint64_t)_ftelli64(z->fp);
    if (z->fileSize == 0) {
        snprintf(err, cap, "not a readable file");
        apak_zipClose(z);
        return NULL;
    }
#else
    (void)st;
    z->fd = open(path, O_RDONLY | O_CLOEXEC);
    if (z->fd < 0) {
        snprintf(err, cap, "%s", strerror(errno));
        free(z);
        return NULL;
    }
    if (fstat(z->fd, &st) != 0 || !S_ISREG(st.st_mode)) {
        snprintf(err, cap, "not a regular file");
        apak_zipClose(z);
        return NULL;
    }
    z->fileSize = (uint64_t)st.st_size;
#endif
    if (findDirectory(z, &cdOffset, &cdSize, &entries, err, cap) != 0) {
        apak_zipClose(z);
        return NULL;
    }
    if (cdSize > ZIP_MAX_CD_BYTES) {
        snprintf(err, cap, "central directory of %llu bytes is too large", (unsigned long long)cdSize);
        apak_zipClose(z);
        return NULL;
    }
    cd = (uint8_t *)malloc(cdSize ? (size_t)cdSize : 1);
    if (!cd || apak_zipPread(z, cd, (size_t)cdSize, cdOffset) != (long)cdSize) {
        free(cd);
        snprintf(err, cap, "cannot read the central directory");
        apak_zipClose(z);
        return NULL;
    }
    if (indexDirectory(z, cd, cdSize, entries, err, cap) != 0) {
        free(cd);
        apak_zipClose(z);
        return NULL;
    }
    free(cd);
    return z;
}

void apak_zipClose(ApakZip *z) {
    if (!z) return;
#if defined(_WIN32)
    if (z->fp) fclose(z->fp);
    z->fp = NULL;
#else
    if (z->fd >= 0) close(z->fd);
#endif
    free(z->entries);
    free(z->names);
    free(z->table);
    free(z);
}

int apak_zipDataOffset(ApakZip *z, const ApakZipEntry *e, uint64_t *offset) {
    uint8_t h[30];
    if (!z || !e) return -1;
    if (apak_zipPread(z, h, sizeof h, e->localOffset) != (long)sizeof h || rd32(h) != 0x04034b50u) return -1;
    *offset = e->localOffset + 30u + rd16(h + 26) + rd16(h + 28);
    if (*offset > z->fileSize || e->compSize > z->fileSize - *offset) return -1;
    return 0;
}

/* ── whole-entry reads ─────────────────────────────────────────────── */

void *apak_zipReadAll(ApakZip *z, const ApakZipEntry *e, size_t maxBytes, size_t *outLen, char *err, size_t cap) {
    uint64_t data;
    uint8_t *out;
    char localErr[160];
    if (!err || !cap) {
        err = localErr;
        cap = sizeof localErr;
    }
    if (outLen) *outLen = 0;
    if (!z || !e) {
        snprintf(err, cap, "no entry");
        return NULL;
    }
    if (e->flags & 1u) {
        snprintf(err, cap, "%s is encrypted", e->name);
        return NULL;
    }
    if (e->size > maxBytes) {
        snprintf(err, cap, "%s is %llu bytes (limit %zu)", e->name, (unsigned long long)e->size, maxBytes);
        return NULL;
    }
    if (apak_zipDataOffset(z, e, &data) != 0) {
        snprintf(err, cap, "%s: bad local header", e->name);
        return NULL;
    }
    out = (uint8_t *)malloc((size_t)e->size + 1);
    if (!out) {
        snprintf(err, cap, "out of memory for %s", e->name);
        return NULL;
    }
    if (e->method == 0) {
        if (e->compSize != e->size || apak_zipPread(z, out, (size_t)e->size, data) != (long)e->size) {
            free(out);
            snprintf(err, cap, "%s: short read", e->name);
            return NULL;
        }
    } else if (e->method == 8) {
        uint8_t *packed;
        size_t got = 0;
        if (e->compSize == 0 || e->compSize > (512ull << 20)) {
            free(out);
            snprintf(err, cap, "%s: %llu compressed bytes is not a readable entry", e->name,
                     (unsigned long long)e->compSize);
            return NULL;
        }
        packed = (uint8_t *)malloc((size_t)e->compSize);
        if (packed && apak_zipPread(z, packed, (size_t)e->compSize, data) != (long)e->compSize) {
            free(packed);
            packed = NULL;
        }
        if (!packed) {
            free(out);
            snprintf(err, cap, "%s: cannot read the compressed data", e->name);
            return NULL;
        }
        if (apak_inflateAll(packed, (size_t)e->compSize, out, (size_t)e->size, &got, err, cap) != 0) {
            free(packed);
            free(out);
            return NULL;
        }
        free(packed);
    } else {
        free(out);
        snprintf(err, cap, "%s uses compression method %u", e->name, (unsigned)e->method);
        return NULL;
    }
    out[e->size] = 0;
    if (outLen) *outLen = (size_t)e->size;
    return out;
}

/* ── streams ───────────────────────────────────────────────────────── */

struct ApakZipStream {
    ApakZip *z;
    const ApakZipEntry *e;
    uint64_t data;     /* file offset of the entry data */
    uint64_t pos;      /* uncompressed position */
    ApakInflate *inf;  /* deflated entries: the decoder, created on first read */
    uint8_t *packed;   /* the entry's compressed bytes, owned here */
};

ApakZipStream *apak_zipStreamOpen(ApakZip *z, const ApakZipEntry *e) {
    ApakZipStream *st;
    uint64_t data;
    if (!z || !e || (e->flags & 1u) || (e->method != 0 && e->method != 8)) return NULL;
    if (e->method == 0 && e->compSize != e->size) return NULL;
    if (e->method == 8 && (e->compSize == 0 || e->compSize > (512ull << 20))) return NULL;
    if (apak_zipDataOffset(z, e, &data) != 0) return NULL;
    st = (ApakZipStream *)calloc(1, sizeof *st);
    if (!st) return NULL;
    st->z = z;
    st->e = e;
    st->data = data;
    return st;
}

/* The compressed bytes are read once (an asset read is sequential anyway) and
 * handed to inflate.c, which keeps a 32 KiB window rather than a second copy
 * of the entry. */
static int streamStart(ApakZipStream *st) {
    char err[160];
    if (st->inf) return 0;
    if (!st->packed) {
        st->packed = (uint8_t *)malloc((size_t)st->e->compSize);
        if (!st->packed) return -1;
        if (apak_zipPread(st->z, st->packed, (size_t)st->e->compSize, st->data) != (long)st->e->compSize) return -1;
    }
    st->inf = apak_inflateOpen(st->packed, (size_t)st->e->compSize, st->e->size, err, sizeof err);
    if (!st->inf) return -1;
    return 0;
}

long apak_zipStreamRead(ApakZipStream *st, void *buf, size_t n) {
    long got;
    if (!st || !buf) return -1;
    if (st->pos >= st->e->size) return 0;
    if (n > st->e->size - st->pos) n = (size_t)(st->e->size - st->pos);
    if (st->e->method == 0) {
        got = apak_zipPread(st->z, buf, n, st->data + st->pos);
        if (got > 0) st->pos += (uint64_t)got;
        return got;
    }
    if (streamStart(st) != 0) return -1;
    got = apak_inflateRead(st->inf, buf, n);
    if (got > 0) st->pos += (uint64_t)got;
    return got;
}

int64_t apak_zipStreamSeek(ApakZipStream *st, int64_t offset, int whence) {
    int64_t target;
    if (!st) return -1;
    target = whence == 0 ? offset : whence == 1 ? (int64_t)st->pos + offset : (int64_t)st->e->size + offset;
    if (target < 0 || (uint64_t)target > st->e->size) return -1;
    if (st->e->method == 0) {
        st->pos = (uint64_t)target;
        return target;
    }
    if ((uint64_t)target < st->pos) {
        apak_inflateClose(st->inf);
        st->inf = NULL;
        st->pos = 0;
    }
    while (st->pos < (uint64_t)target) {
        uint8_t skip[4096];
        uint64_t want = (uint64_t)target - st->pos;
        long got = apak_zipStreamRead(st, skip, want > sizeof skip ? sizeof skip : (size_t)want);
        if (got <= 0) return -1;
    }
    return (int64_t)st->pos;
}

int64_t apak_zipStreamTell(const ApakZipStream *st) { return st ? (int64_t)st->pos : -1; }

void apak_zipStreamClose(ApakZipStream *st) {
    if (!st) return;
    apak_inflateClose(st->inf);
    free(st->packed);
    free(st);
}

