/* inflate_malformed_test.c — a corrupt APK entry must never take the runtime
 * down. Every one of these inputs is something a truncated download, a bad
 * flash or a hostile zip can hand the decoder: cut short at every byte, with
 * random bit flips, with impossible block headers. The decoder may refuse any
 * of them, but it must refuse with a reason and must not read or write outside
 * the buffers it was given (build this with -fsanitize=address and it is the
 * sanitizer that checks that part).
 *
 * Usage: inflate_malformed_test
 * Exit 0 when every input was either decoded or refused cleanly.
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "inflate.h"

static unsigned rngState = 0x12345678u;
static unsigned rnd(void) {
    rngState = rngState * 1103515245u + 12345u;
    return (rngState >> 16) & 0x7fff;
}

int main(void) {
    /* A valid stream to mutate: text with repeats, so it carries matches. */
    static const char *text =
        "the quick brown fox jumps over the lazy dog. the quick brown fox jumps over the lazy dog again and again. ";
    uint8_t raw[1024];
    size_t rawLen = 0, i;
    /* Build the fixture stream with the encoder-less path: stored blocks are
     * legal DEFLATE, and a stored block is exactly the shape a corrupt length,
     * a cut-short block or a bad NLEN attacks. */
    uint8_t comp[2048];
    size_t compLen = 0, at = 0, tries = 0;
    long checked = 0;

    while (rawLen + strlen(text) < sizeof raw) {
        memcpy(raw + rawLen, text, strlen(text));
        rawLen += strlen(text);
    }
    for (i = 0; i < 3; i++) {
        size_t chunk = rawLen / 3;
        unsigned len = (unsigned)(i == 2 ? rawLen - 2 * chunk : chunk);
        comp[at++] = (uint8_t)(i == 2 ? 1 : 0); /* BFINAL on the last block */
        comp[at++] = (uint8_t)(len & 0xff);
        comp[at++] = (uint8_t)((len >> 8) & 0xff);
        comp[at++] = (uint8_t)(~len & 0xff);
        comp[at++] = (uint8_t)((~len >> 8) & 0xff);
        at += (size_t)0;
        compLen = at;
        /* the bytes themselves are appended by the caller below via raw */
        at += len;
    }
    /* Lay the block payloads in after their headers. */
    {
        uint8_t out[2048];
        size_t o = 0, r = 0;
        for (i = 0; i < 3; i++) {
            size_t chunk = rawLen / 3;
            unsigned len = (unsigned)(i == 2 ? rawLen - 2 * chunk : chunk);
            out[o++] = (uint8_t)(i == 2 ? 1 : 0);
            out[o++] = (uint8_t)(len & 0xff);
            out[o++] = (uint8_t)((len >> 8) & 0xff);
            out[o++] = (uint8_t)(~len & 0xff);
            out[o++] = (uint8_t)((~len >> 8) & 0xff);
            memcpy(out + o, raw + r, len);
            o += len;
            r += len;
        }
        memcpy(comp, out, o);
        compLen = o;
    }
    /* The fixture itself must decode, or the mutations prove nothing. */
    {
        uint8_t *out = malloc(rawLen + 1);
        size_t used = 0;
        char err[200];
        memset(err, 0, sizeof err);
        if (!out) return 1;
        if (apak_inflateAll(comp, compLen, out, rawLen, &used, err, sizeof err) != 0 ||
            used != rawLen || memcmp(out, raw, rawLen) != 0) {
            printf("FAIL: the stored-block fixture does not decode: %s\n", err[0] ? err : "(no reason)");
            free(out);
            return 1;
        }
        free(out);
    }
    /* Cut short at every length: a truncated entry is the common failure. */
    for (i = 0; i < compLen; i++) {
        uint8_t *out = malloc(rawLen + 1);
        size_t used = 0;
        char err[200];
        memset(err, 0, sizeof err);
        if (!out) return 1;
        if (apak_inflateAll(comp, i, out, rawLen, &used, err, sizeof err) == 0) {
            printf("FAIL: a stream truncated to %lu of %lu bytes decoded\n", (unsigned long)i,
                   (unsigned long)compLen);
            free(out);
            return 1;
        }
        if (!err[0]) {
            printf("FAIL: a stream truncated to %lu bytes was refused without a reason\n", (unsigned long)i);
            free(out);
            return 1;
        }
        free(out);
        checked++;
    }
    /* Random bit flips: a corrupted block header, length code or stored length.
     * Most flips are refused; a flip that still decodes is a valid stream and
     * is fine. What matters is that none of them crash, hang or read past the
     * buffer, and that a refusal always carries a reason. */
    for (tries = 0; tries < 4000; tries++) {
        uint8_t bad[2048];
        uint8_t *out = malloc(rawLen + 1);
        size_t used = 0, flips = 1 + rnd() % 6;
        char err[200];
        int rc;
        if (!out) return 1;
        memcpy(bad, comp, compLen);
        for (i = 0; i < flips; i++) bad[rnd() % compLen] ^= (uint8_t)(1u << (rnd() % 8));
        memset(err, 0, sizeof err);
        rc = apak_inflateAll(bad, compLen - (rnd() % 4), out, rawLen, &used, err,
                             sizeof err) /* the trailing cut is part of the input */;
        if (rc != 0 && !err[0]) {
            printf("FAIL: a corrupted stream was refused without a reason\n");
            free(out);
            return 1;
        }
        if (rc == 0 && used != rawLen) {
            printf("FAIL: a corrupted stream decoded to %lu of %lu bytes\n", (unsigned long)used,
                   (unsigned long)rawLen);
            free(out);
            return 1;
        }
        free(out);
        checked++;
    }
    /* Impossible headers: block type 3, a dynamic block claiming more symbols
     * than RFC 1951 defines, and an empty input. */
    {
        static const struct {
            const char *what;
            uint8_t bytes[16];
            size_t len;
        } cases[] = {
            { "nothing at all", { 0 }, 0 },
            { "block type 3", { 0x07, 0x00 }, 2 },
            { "a dynamic block with no symbol count", { 0x05 }, 1 },
            { "a dynamic block claiming 32 literals", { 0x05, 0xff, 0xff, 0xff, 0xff }, 5 },
            { "a stored block whose length does not match", { 0x01, 0x02, 0x00, 0x00, 0x00, 'a', 'b' }, 7 },
            { "a stream that ends inside a fixed block", { 0x03, 0x00 }, 2 },
        };
        size_t k;
        for (k = 0; k < sizeof cases / sizeof cases[0]; k++) {
            uint8_t *out = malloc(rawLen + 1);
            size_t used = 0;
            char err[200];
            memset(err, 0, sizeof err);
            if (!out) return 1;
            if (apak_inflateAll(cases[k].bytes, cases[k].len, out, rawLen, &used, err, sizeof err) == 0) {
                printf("FAIL: %s decoded as if it were a stream\n", cases[k].what);
                free(out);
                return 1;
            }
            if (!err[0]) {
                printf("FAIL: %s was refused without a reason\n", cases[k].what);
                free(out);
                return 1;
            }
            free(out);
            checked++;
        }
    }
    printf("SUCCESS: every malformed stream was refused with a reason (%ld inputs, no crash)\n", checked);
    return 0;
}
