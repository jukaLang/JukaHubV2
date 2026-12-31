/* inflate_zlib_test.c — the runtime's DEFLATE decoder against zlib's output.
 *
 * `src/inflate.c` is what turns an APK's compressed entries into the bytes an
 * app reads, and it is the only decoder this runtime has. The hand-written
 * fixtures in `apkzip_test.c` cover the block shapes RFC 1951 defines; this
 * check covers the shapes a packer actually writes: real zlib at every level,
 * every strategy and every window size, plus multi-block streams from flush
 * points. `mkinflatevectors.py` writes them and this decodes every one and
 * requires the exact bytes back, whole and in odd-sized streaming reads.
 *
 * Usage: inflate_zlib_test VECTORS [first-vector-index]
 * Exit 0 when every vector decoded to what zlib put in.
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "inflate.h"

static unsigned char *slurp(const char *path, size_t *len) {
    FILE *f = fopen(path, "rb");
    unsigned char *buf;
    long n;
    if (!f) return NULL;
    if (fseek(f, 0, SEEK_END) != 0) {
        fclose(f);
        return NULL;
    }
    n = ftell(f);
    if (n < 0) {
        fclose(f);
        return NULL;
    }
    rewind(f);
    buf = (unsigned char *)malloc((size_t)n + 1);
    if (!buf) {
        fclose(f);
        return NULL;
    }
    if (fread(buf, 1, (size_t)n, f) != (size_t)n) {
        free(buf);
        fclose(f);
        return NULL;
    }
    fclose(f);
    *len = (size_t)n;
    return buf;
}

static uint32_t rd32(const unsigned char *p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
}

/* Decode `comp` and require exactly `raw`. Whole-buffer first, then the same
 * stream pulled through reads of 1, 3, 7 and 8192 bytes — a decoder that is
 * right in one call and wrong when the caller wants a byte at a time is a
 * decoder that corrupts a large asset. */
static int checkOne(int idx, const unsigned char *comp, size_t compLen, const unsigned char *raw, size_t rawLen) {
    static const size_t chunks[] = { 1, 3, 7, 8192, 0 };
    size_t used = 0, i;
    char err[200];
    unsigned char *out = (unsigned char *)malloc(rawLen ? rawLen : 1);
    int rc;

    if (!out) return -1;
    memset(err, 0, sizeof err);
    rc = apak_inflateAll(comp, compLen, out, rawLen, &used, err, sizeof err);
    if (rc != 0) {
        printf("FAIL: vector %d (%lu raw, %lu compressed) did not decode: %s\n", idx, (unsigned long)rawLen,
               (unsigned long)compLen, err[0] ? err : "(no reason given)");
        free(out);
        return -1;
    }
    if (used != rawLen || (rawLen && memcmp(out, raw, rawLen) != 0)) {
        size_t at = 0;
        while (at < rawLen && out[at] == raw[at]) at++;
        printf("FAIL: vector %d decoded %lu of %lu bytes, first difference at %lu\n", idx, (unsigned long)used,
               (unsigned long)rawLen, (unsigned long)at);
        free(out);
        return -1;
    }
    for (i = 0; chunks[i]; i++) {
        ApakInflate *inf = apak_inflateOpen(comp, compLen, rawLen, err, sizeof err);
        size_t got = 0;
        long r;
        if (!inf) {
            printf("FAIL: vector %d could not open the stream for %lu-byte reads: %s\n", idx,
                   (unsigned long)chunks[i], err[0] ? err : "(no reason given)");
            free(out);
            return -1;
        }
        while (got < rawLen) {
            size_t want = chunks[i] < rawLen - got ? chunks[i] : rawLen - got;
            r = apak_inflateRead(inf, out + got, want);
            if (r <= 0) break;
            got += (size_t)r;
        }
        /* one more read must report the end, not more data */
        if (got == rawLen && !apak_inflateDone(inf)) {
            unsigned char probe;
            r = apak_inflateRead(inf, &probe, 1);
            if (r != 0) got = rawLen + 1;
        }
        if (got != rawLen || (rawLen && memcmp(out, raw, rawLen) != 0)) {
            printf("FAIL: vector %d differs when read in %lu-byte pieces (%lu of %lu bytes)\n", idx,
                   (unsigned long)chunks[i], (unsigned long)got, (unsigned long)rawLen);
            apak_inflateClose(inf);
            free(out);
            return -1;
        }
        apak_inflateClose(inf);
    }
    free(out);
    return 0;
}

/* An archive entry whose declared size is wrong is a corrupt download, and the
 * decoder must say so instead of handing back a short or over-long buffer. */
static int checkWrongSize(const unsigned char *comp, size_t compLen, size_t rawLen) {
    char err[200];
    unsigned char *out;
    size_t used = 0;
    int rc;
    if (rawLen == 0) return 0; /* nothing to shorten */
    out = (unsigned char *)malloc(rawLen + 1);
    if (!out) return -1;
    memset(err, 0, sizeof err);
    rc = apak_inflateAll(comp, compLen, out, rawLen - 1, &used, err, sizeof err);
    if (rc == 0) {
        printf("FAIL: a stream longer than the declared size decoded as if it were not\n");
        free(out);
        return -1;
    }
    if (!err[0]) {
        printf("FAIL: a too-short declared size was refused without a reason\n");
        free(out);
        return -1;
    }
    memset(err, 0, sizeof err);
    used = 0;
    rc = apak_inflateAll(comp, compLen, out, rawLen + 1, &used, err, sizeof err);
    if (rc == 0) {
        printf("FAIL: a stream shorter than the declared size decoded as if it were not\n");
        free(out);
        return -1;
    }
    free(out);
    return 0;
}

int main(int argc, char **argv) {
    size_t len = 0, pos = 0;
    unsigned char *file;
    uint32_t count, i;
    int first = 0, checked = 0, failed = 0;

    if (argc < 2) {
        printf("usage: %s VECTORS [first-vector-index]\n", argv[0]);
        return 2;
    }
    if (argc > 2) first = atoi(argv[2]);
    file = slurp(argv[1], &len);
    if (!file) {
        printf("FAIL: cannot read %s\n", argv[1]);
        return 1;
    }
    if (len < 8 || memcmp(file, "INFZ", 4) != 0) {
        printf("FAIL: %s is not an inflate vector file\n", argv[1]);
        free(file);
        return 1;
    }
    count = rd32(file + 4);
    pos = 8;
    printf("inflate vs zlib: %u vectors in %s\n", count, argv[1]);
    for (i = 0; i < count; i++) {
        uint32_t rawLen, compLen;
        const unsigned char *comp, *raw;
        if (pos + 8 > len) {
            printf("FAIL: vector file ends at vector %u\n", i);
            failed++;
            break;
        }
        rawLen = rd32(file + pos);
        compLen = rd32(file + pos + 4);
        pos += 8;
        if (pos + compLen + rawLen > len) {
            printf("FAIL: vector file ends inside vector %u\n", i);
            failed++;
            break;
        }
        comp = file + pos;
        raw = comp + compLen;
        pos += compLen + rawLen;
        if ((int)i < first) continue;
        checked++;
        if (checkOne((int)i, comp, compLen, raw, rawLen) != 0) failed++;
        if (checkWrongSize(comp, compLen, rawLen) != 0) failed++;
    }
    free(file);
    if (failed) {
        printf("FAIL: %d of %d zlib streams did not decode\n", failed, checked);
        return 1;
    }
    printf("SUCCESS: %d zlib streams decoded to their exact bytes, whole and in pieces\n", checked);
    return 0;
}
