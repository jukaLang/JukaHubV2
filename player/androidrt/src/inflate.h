/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* inflate.h — raw DEFLATE (RFC 1951), decoded here rather than by zlib.
 *
 * An APK is a zip, and nearly every entry in one is DEFLATE-compressed, so a
 * runtime that cannot inflate can show an app's assets only when the packer
 * happened to store them. This is the decoder for that: stored, fixed-Huffman
 * and dynamic-Huffman blocks, all the length/distance codes, with a 32 KiB
 * history window so a large entry is decoded in pieces instead of all at
 * once. No zlib, no headers, no link-time or run-time dependency — the same
 * source is built into the device loader and the host smoke tests.
 *
 * The decoder is told the uncompressed size the zip directory declares and
 * insists on producing exactly that: a truncated stream, a corrupt one and a
 * stream that runs long are each a clean error with a reason, never a
 * short or half-filled buffer handed back to the app.
 */
#ifndef ANDROIDRT_INFLATE_H
#define ANDROIDRT_INFLATE_H

#include <stddef.h>
#include <stdint.h>

typedef struct ApakInflate ApakInflate;

/* Start decoding src[0..srcLen), expected to produce exactly outLen bytes.
 * The source buffer must stay alive until apak_inflateClose. NULL with a
 * reason in err when the stream is already broken (bad block header). */
ApakInflate *apak_inflateOpen(const uint8_t *src, size_t srcLen, uint64_t outLen, char *err, size_t cap);

/* Read up to n bytes: > 0 count, 0 at the end of the stream, -1 on error
 * (apak_inflateError names it). In stream mode 0 can also mean the input
 * buffer ran dry; apak_inflateNeedInput() says which. */
long apak_inflateRead(ApakInflate *inf, void *buf, size_t n);

/* A streaming inflater for zlib's inflateInit2_/inflate/inflateEnd: the
 * compressed data arrives in chunks and the decoded size is not known in
 * advance. apak_inflateSetInput replaces the input buffer once the previous
 * one is consumed (apak_inflateInputUsed reports how much was taken). */
ApakInflate *apak_inflateOpenStream(void);
void apak_inflateSetInput(ApakInflate *inf, const uint8_t *src, size_t len);
size_t apak_inflateInputUsed(const ApakInflate *inf);
int apak_inflateNeedInput(const ApakInflate *inf);

/* Bytes decoded so far, whether the final block has been seen, and why it
 * stopped when it did. */
uint64_t apak_inflateProduced(const ApakInflate *inf);
int apak_inflateDone(const ApakInflate *inf);
const char *apak_inflateError(const ApakInflate *inf);
void apak_inflateClose(ApakInflate *inf);

/* The whole entry in one call: 0 on success and *outUsed = outLen, -1 with a
 * reason otherwise. out may be NULL only when outLen is 0. */
int apak_inflateAll(const uint8_t *src, size_t srcLen, void *out, size_t outLen, size_t *outUsed, char *err,
                    size_t cap);

#endif /* ANDROIDRT_INFLATE_H */
