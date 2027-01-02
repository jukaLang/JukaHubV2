/* mediandk_test.c — libmediandk.so, driven the way an NDK media player drives it.
 *
 * The shim (src/mediandkshim.c) has real software pieces and honest refusals.
 * This test is the whole path without a device, in seven parts:
 *
 *   1. AMediaFormat's typed keys, toString, copy and clear, plus the exported
 *      key string variables a library reads as data symbols;
 *   2. AMediaCodecCryptoInfo's data fields;
 *   3. AMediaExtractor on the MP3 fixture through a custom AMediaDataSource
 *      (track format, every frame, its timestamps, seek, track selection);
 *   4. the same extractor through a file path and a file descriptor, and the
 *      honest refusals for an unknown container and a network URL;
 *   5. a generated PCM WAV file through the extractor and the audio/raw
 *      pass-through decoder, byte for byte;
 *   6. the same MP3 fixture through the extractor and the audio/mpeg software
 *      decoder into 48 kHz stereo PCM, with the output format and EOS flag;
 *   7. refusals that must be refusals: video decoders, encoders, async mode,
 *      the muxer, DRM/crypto and ImageReader all answer unsupported or NULL.
 *
 * Usage: mediandk_test [<scratch file path>]
 */
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#if !defined(_WIN32)
#include <fcntl.h>
#include <unistd.h>
#endif

#include "fixture_mp3.h"

typedef int media_status_t;
typedef struct AMediaFormat AMediaFormat;
typedef struct AMediaCodec AMediaCodec;
typedef struct AMediaCodecCryptoInfo AMediaCodecCryptoInfo;
typedef struct AMediaExtractor AMediaExtractor;
typedef struct AMediaMuxer AMediaMuxer;
typedef struct AMediaDrm AMediaDrm;
typedef struct AMediaCrypto AMediaCrypto;
typedef struct AMediaDataSource AMediaDataSource;
typedef struct AImageReader AImageReader;
typedef struct AMediaCodecBufferInfo {
    int32_t offset;
    int32_t size;
    int64_t presentationTimeUs;
    uint32_t flags;
} AMediaCodecBufferInfo;

typedef struct AMediaCodecOnAsyncNotifyCallback {
    void *a, *b, *c, *d;
} AMediaCodecOnAsyncNotifyCallback;

/* Error values the test asserts on, spelled as media/NdkMediaError.h does. */
enum {
    AMEDIA_OK = 0,
    AMEDIA_ERROR_UNSUPPORTED = -10002,
    AMEDIA_ERROR_INVALID_OBJECT = -10003,
    AMEDIA_ERROR_INVALID_OPERATION = -10005,
    AMEDIA_ERROR_END_OF_STREAM = -10006,
    AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED = -2,
    AMEDIACODEC_INFO_TRY_AGAIN_LATER = -1,
    AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM = 4
};

/* The key variables are data symbols in libmediandk.so. */
extern const char *AMEDIAFORMAT_KEY_MIME;
extern const char *AMEDIAFORMAT_KEY_SAMPLE_RATE;
extern const char *AMEDIAFORMAT_KEY_CHANNEL_COUNT;
extern const char *AMEDIAFORMAT_KEY_PCM_ENCODING;
extern const char *AMEDIAFORMAT_KEY_WIDTH;
extern const char *AMEDIAFORMAT_KEY_DURATION;
extern const char *AMEDIACODEC_KEY_LOW_LATENCY;
extern const char *AMediaCodecInfo_FEATURE_AdaptivePlayback;

AMediaFormat *AMediaFormat_new(void);
media_status_t AMediaFormat_delete(AMediaFormat *);
const char *AMediaFormat_toString(AMediaFormat *);
void AMediaFormat_setInt32(AMediaFormat *, const char *name, int32_t value);
void AMediaFormat_setInt64(AMediaFormat *, const char *name, int64_t value);
void AMediaFormat_setFloat(AMediaFormat *, const char *name, float value);
void AMediaFormat_setDouble(AMediaFormat *, const char *name, double value);
void AMediaFormat_setSize(AMediaFormat *, const char *name, size_t value);
void AMediaFormat_setString(AMediaFormat *, const char *name, const char *value);
void AMediaFormat_setBuffer(AMediaFormat *, const char *name, const void *data, size_t size);
void AMediaFormat_setRect(AMediaFormat *, const char *name, int32_t l, int32_t t, int32_t r,
                          int32_t b);
bool AMediaFormat_getInt32(AMediaFormat *, const char *name, int32_t *out);
bool AMediaFormat_getInt64(AMediaFormat *, const char *name, int64_t *out);
bool AMediaFormat_getFloat(AMediaFormat *, const char *name, float *out);
bool AMediaFormat_getDouble(AMediaFormat *, const char *name, double *out);
bool AMediaFormat_getSize(AMediaFormat *, const char *name, size_t *out);
bool AMediaFormat_getString(AMediaFormat *, const char *name, const char **out);
bool AMediaFormat_getBuffer(AMediaFormat *, const char *name, void **data, size_t *size);
bool AMediaFormat_getRect(AMediaFormat *, const char *name, int32_t *l, int32_t *t, int32_t *r,
                          int32_t *b);
void AMediaFormat_clear(AMediaFormat *);
media_status_t AMediaFormat_copy(AMediaFormat *to, AMediaFormat *from);

AMediaCodecCryptoInfo *AMediaCodecCryptoInfo_new(int n, uint8_t key[16], uint8_t iv[16], int mode,
                                                 size_t *clear, size_t *enc);
media_status_t AMediaCodecCryptoInfo_delete(AMediaCodecCryptoInfo *);
void AMediaCodecCryptoInfo_setPattern(AMediaCodecCryptoInfo *, void *pattern);
size_t AMediaCodecCryptoInfo_getNumSubSamples(AMediaCodecCryptoInfo *);
media_status_t AMediaCodecCryptoInfo_getKey(AMediaCodecCryptoInfo *, uint8_t *dst);
media_status_t AMediaCodecCryptoInfo_getIV(AMediaCodecCryptoInfo *, uint8_t *dst);
int AMediaCodecCryptoInfo_getMode(AMediaCodecCryptoInfo *);
media_status_t AMediaCodecCryptoInfo_getClearBytes(AMediaCodecCryptoInfo *, size_t *dst);
media_status_t AMediaCodecCryptoInfo_getEncryptedBytes(AMediaCodecCryptoInfo *, size_t *dst);

AMediaDataSource *AMediaDataSource_new(void);
void AMediaDataSource_delete(AMediaDataSource *);
void AMediaDataSource_setUserdata(AMediaDataSource *, void *userdata);
void AMediaDataSource_setReadAt(AMediaDataSource *, long long (*cb)(void *, long long, void *, size_t));
void AMediaDataSource_setGetSize(AMediaDataSource *, long long (*cb)(void *));
void AMediaDataSource_setClose(AMediaDataSource *, void (*cb)(void *));
void AMediaDataSource_setGetAvailableSize(AMediaDataSource *, long long (*cb)(void *, long long));
void AMediaDataSource_close(AMediaDataSource *);

AMediaExtractor *AMediaExtractor_new(void);
media_status_t AMediaExtractor_delete(AMediaExtractor *);
media_status_t AMediaExtractor_setDataSource(AMediaExtractor *, const char *location);
media_status_t AMediaExtractor_setDataSourceFd(AMediaExtractor *, int fd, long long offset,
                                               long long length);
media_status_t AMediaExtractor_setDataSourceCustom(AMediaExtractor *, AMediaDataSource *src);
size_t AMediaExtractor_getTrackCount(AMediaExtractor *);
AMediaFormat *AMediaExtractor_getTrackFormat(AMediaExtractor *, size_t idx);
media_status_t AMediaExtractor_selectTrack(AMediaExtractor *, size_t idx);
media_status_t AMediaExtractor_unselectTrack(AMediaExtractor *, size_t idx);
long long AMediaExtractor_readSampleData(AMediaExtractor *, uint8_t *buffer, size_t capacity);
uint32_t AMediaExtractor_getSampleFlags(AMediaExtractor *);
int AMediaExtractor_getSampleTrackIndex(AMediaExtractor *);
int64_t AMediaExtractor_getSampleTime(AMediaExtractor *);
bool AMediaExtractor_advance(AMediaExtractor *);
media_status_t AMediaExtractor_seekTo(AMediaExtractor *, int64_t seekPosUs, int mode);
AMediaFormat *AMediaExtractor_getFileFormat(AMediaExtractor *);
long long AMediaExtractor_getSampleSize(AMediaExtractor *);

AMediaCodec *AMediaCodec_createDecoderByType(const char *mime_type);
AMediaCodec *AMediaCodec_createEncoderByType(const char *mime_type);
media_status_t AMediaCodec_delete(AMediaCodec *);
media_status_t AMediaCodec_configure(AMediaCodec *, const AMediaFormat *format, void *surface,
                                     void *crypto, uint32_t flags);
media_status_t AMediaCodec_start(AMediaCodec *);
media_status_t AMediaCodec_stop(AMediaCodec *);
media_status_t AMediaCodec_flush(AMediaCodec *);
uint8_t *AMediaCodec_getInputBuffer(AMediaCodec *, size_t idx, size_t *out_size);
uint8_t *AMediaCodec_getOutputBuffer(AMediaCodec *, size_t idx, size_t *out_size);
long long AMediaCodec_dequeueInputBuffer(AMediaCodec *, int64_t timeoutUs);
media_status_t AMediaCodec_queueInputBuffer(AMediaCodec *, size_t idx, long long offset,
                                            size_t size, uint64_t time, uint32_t flags);
long long AMediaCodec_dequeueOutputBuffer(AMediaCodec *, AMediaCodecBufferInfo *info,
                                          int64_t timeoutUs);
media_status_t AMediaCodec_releaseOutputBuffer(AMediaCodec *, size_t idx, bool render);
AMediaFormat *AMediaCodec_getOutputFormat(AMediaCodec *);
AMediaFormat *AMediaCodec_getInputFormat(AMediaCodec *);
media_status_t AMediaCodec_getName(AMediaCodec *, char **out_name);
void AMediaCodec_releaseName(AMediaCodec *, char *name);
media_status_t AMediaCodec_setAsyncNotifyCallback(AMediaCodec *,
                                                  AMediaCodecOnAsyncNotifyCallback callback,
                                                  void *userdata);

AMediaMuxer *AMediaMuxer_new(int fd, int format);
bool AMediaDrm_isCryptoSchemeSupported(const uint8_t *uuid, const char *mimeType);
AMediaDrm *AMediaDrm_createByUUID(const uint8_t *uuid);
media_status_t AMediaDrm_openSession(AMediaDrm *, void *sessionId);
bool AMediaCrypto_isCryptoSchemeSupported(const uint8_t uuid[16]);
AMediaCrypto *AMediaCrypto_new(const uint8_t uuid[16], const void *initData, size_t initDataSize);
media_status_t AImageReader_new(int32_t width, int32_t height, int32_t format, int32_t maxImages,
                                AImageReader **reader);

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}
static void checkInt(int ok, const char *what, long got, long want) {
    char d[128];
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        snprintf(d, sizeof d, "got %ld, want %ld", got, want);
        printf("FAIL: %s - %s\n", what, d);
        failures++;
    }
}

/* ── custom data source over an in-memory byte buffer ──────────────────── */

typedef struct MemSource {
    const uint8_t *data;
    size_t len;
    int closed;
} MemSource;

static long long memReadAt(void *userdata, long long offset, void *buffer, size_t size) {
    MemSource *m = (MemSource *)userdata;
    size_t off = (size_t)offset;
    size_t n;
    if (off >= m->len) return 0;
    n = m->len - off;
    if (n > size) n = size;
    memcpy(buffer, m->data + off, n);
    return (long long)n;
}
static long long memGetSize(void *userdata) { return (long long)((MemSource *)userdata)->len; }
static void memClose(void *userdata) { ((MemSource *)userdata)->closed = 1; }

static AMediaDataSource *makeSource(MemSource *m) {
    AMediaDataSource *ds = AMediaDataSource_new();
    if (!ds) return NULL;
    AMediaDataSource_setUserdata(ds, m);
    AMediaDataSource_setReadAt(ds, memReadAt);
    AMediaDataSource_setGetSize(ds, memGetSize);
    AMediaDataSource_setClose(ds, memClose);
    return ds;
}

/* ── a generated 16-bit stereo 48 kHz PCM WAV ──────────────────────────── */

static uint8_t g_wav[2048];
static size_t g_wavLen;
static int16_t g_wavSamples[480 * 2];

static void put32(uint8_t *p, uint32_t v) {
    p[0] = (uint8_t)v;
    p[1] = (uint8_t)(v >> 8);
    p[2] = (uint8_t)(v >> 16);
    p[3] = (uint8_t)(v >> 24);
}
static void put16(uint8_t *p, uint16_t v) {
    p[0] = (uint8_t)v;
    p[1] = (uint8_t)(v >> 8);
}

static void buildWav(void) {
    const int frames = 480;
    const uint32_t dataBytes = (uint32_t)frames * 4u;
    uint8_t *p = g_wav;
    int i;
    for (i = 0; i < frames * 2; i++) g_wavSamples[i] = (int16_t)((i * 37) % 30001 - 15000);
    memcpy(p, "RIFF", 4);
    put32(p + 4, 36 + dataBytes);
    memcpy(p + 8, "WAVE", 4);
    memcpy(p + 12, "fmt ", 4);
    put32(p + 16, 16);
    put16(p + 20, 1);
    put16(p + 22, 2);
    put32(p + 24, 48000);
    put32(p + 28, 48000 * 4);
    put16(p + 32, 4);
    put16(p + 34, 16);
    memcpy(p + 36, "data", 4);
    put32(p + 40, dataBytes);
    for (i = 0; i < frames * 2; i++) put16(p + 44 + i * 2, (uint16_t)g_wavSamples[i]);
    g_wavLen = 44 + dataBytes;
}

/* ── part 1: AMediaFormat ──────────────────────────────────────────────── */

static void testFormat(void) {
    AMediaFormat *f = AMediaFormat_new();
    AMediaFormat *g = AMediaFormat_new();
    int32_t i32 = 0;
    int64_t i64 = 0;
    float fl = 0;
    double dbl = 0;
    size_t sz = 0;
    const char *str = NULL;
    uint8_t *buf = NULL;
    size_t bufLen = 0;
    int32_t l = 0, t = 0, r = 0, b = 0;
    const uint8_t payload[4] = {1, 2, 3, 4};
    const char *s;

    check(f && g, "AMediaFormat_new returns a format", NULL);
    check(strcmp(AMEDIAFORMAT_KEY_MIME, "mime") == 0 &&
              strcmp(AMEDIAFORMAT_KEY_SAMPLE_RATE, "sample-rate") == 0 &&
              strcmp(AMEDIAFORMAT_KEY_DURATION, "durationUs") == 0,
          "the exported key variables hold the platform strings", NULL);
    check(strcmp(AMEDIACODEC_KEY_LOW_LATENCY, "low-latency") == 0 &&
              strcmp(AMediaCodecInfo_FEATURE_AdaptivePlayback, "adaptive-playback") == 0,
          "the codec key and feature variables are exported too", NULL);

    AMediaFormat_setString(f, AMEDIAFORMAT_KEY_MIME, "audio/mpeg");
    AMediaFormat_setInt32(f, AMEDIAFORMAT_KEY_WIDTH, 640);
    AMediaFormat_setInt64(f, AMEDIAFORMAT_KEY_DURATION, 123456789LL);
    AMediaFormat_setFloat(f, "frame-rate", 29.97f);
    AMediaFormat_setDouble(f, "exact-rate", 1.5);
    AMediaFormat_setSize(f, "size-hint", 4096);
    AMediaFormat_setBuffer(f, "csd-0", payload, sizeof payload);
    AMediaFormat_setRect(f, "crop", 1, 2, 30, 40);

    check(AMediaFormat_getString(f, "mime", &str) && strcmp(str, "audio/mpeg") == 0,
          "string values round-trip", NULL);
    check(AMediaFormat_getInt32(f, "width", &i32) && i32 == 640, "int32 values round-trip", NULL);
    check(AMediaFormat_getInt64(f, "width", &i64) && i64 == 640,
          "getInt64 widens an int32 value", NULL);
    check(AMediaFormat_getInt64(f, "durationUs", &i64) && i64 == 123456789LL,
          "int64 values round-trip", NULL);
    check(AMediaFormat_getFloat(f, "frame-rate", &fl) && fl > 29.9f && fl < 30.1f,
          "float values round-trip", NULL);
    check(AMediaFormat_getDouble(f, "exact-rate", &dbl) && dbl == 1.5,
          "double values round-trip", NULL);
    check(AMediaFormat_getSize(f, "size-hint", &sz) && sz == 4096, "size values round-trip", NULL);
    check(AMediaFormat_getBuffer(f, "csd-0", (void **)&buf, &bufLen) && buf && bufLen == 4 &&
              memcmp(buf, payload, 4) == 0,
          "buffer values round-trip", NULL);
    check(AMediaFormat_getRect(f, "crop", &l, &t, &r, &b) && l == 1 && t == 2 && r == 30 && b == 40,
          "rect values round-trip", NULL);
    check(!AMediaFormat_getInt32(f, "no-such-key", &i32) &&
              !AMediaFormat_getString(f, "no-such-key", &str),
          "a missing key answers false", NULL);
    check(!AMediaFormat_getInt32(f, "mime", &i32) && !AMediaFormat_getString(f, "width", &str),
          "a type mismatch answers false instead of reinterpreting bytes", NULL);

    s = AMediaFormat_toString(f);
    check(s && strstr(s, "mime=\"audio/mpeg\"") && strstr(s, "width=640") &&
              strstr(s, "durationUs=123456789") && strstr(s, "csd-0=0x01020304") &&
              strstr(s, "crop=(1,2,30,40)"),
          "toString is a readable dump of every entry", s ? s : "(null)");

    check(AMediaFormat_copy(g, f) == AMEDIA_OK && AMediaFormat_getInt32(g, "width", &i32) &&
              i32 == 640 && AMediaFormat_getBuffer(g, "csd-0", (void **)&buf, &bufLen) &&
              bufLen == 4 && buf != payload,
          "copy is a deep copy of the format", NULL);
    AMediaFormat_clear(g);
    check(!AMediaFormat_getInt32(g, "width", &i32) && AMediaFormat_copy(NULL, f) != AMEDIA_OK,
          "clear removes every key and a null copy is an error", NULL);
    check(AMediaFormat_delete(f) == AMEDIA_OK && AMediaFormat_delete(g) == AMEDIA_OK,
          "AMediaFormat_delete frees the format", NULL);
}

/* ── part 2: crypto info ───────────────────────────────────────────────── */

static void testCryptoInfo(void) {
    uint8_t key[16], iv[16], gotKey[16], gotIv[16];
    size_t clear[2] = {5, 7}, enc[2] = {11, 13}, gotClear[2] = {0, 0}, gotEnc[2] = {0, 0};
    struct { int32_t encryptBlocks, skipBlocks; } pat = {1, 9};
    AMediaCodecCryptoInfo *ci;
    int i;
    for (i = 0; i < 16; i++) {
        key[i] = (uint8_t)(i + 1);
        iv[i] = (uint8_t)(0x80 + i);
    }
    ci = AMediaCodecCryptoInfo_new(2, key, iv, 1, clear, enc);
    check(ci && AMediaCodecCryptoInfo_getNumSubSamples(ci) == 2,
          "AMediaCodecCryptoInfo_new creates the sub-sample table", NULL);
    AMediaCodecCryptoInfo_setPattern(ci, &pat);
    AMediaCodecCryptoInfo_getKey(ci, gotKey);
    AMediaCodecCryptoInfo_getIV(ci, gotIv);
    AMediaCodecCryptoInfo_getClearBytes(ci, gotClear);
    AMediaCodecCryptoInfo_getEncryptedBytes(ci, gotEnc);
    check(memcmp(gotKey, key, 16) == 0 && memcmp(gotIv, iv, 16) == 0 &&
              AMediaCodecCryptoInfo_getMode(ci) == 1,
          "key, iv and mode come back", NULL);
    check(gotClear[0] == 5 && gotClear[1] == 7 && gotEnc[0] == 11 && gotEnc[1] == 13,
          "clear and encrypted sub-sample sizes come back", NULL);
    check(AMediaCodecCryptoInfo_delete(ci) == AMEDIA_OK &&
              AMediaCodecCryptoInfo_delete(NULL) == AMEDIA_OK,
          "AMediaCodecCryptoInfo_delete accepts its object and null", NULL);
}

/* ── part 3: extractor on the MP3 fixture through a custom source ──────── */

static void testExtractorMp3(void) {
    MemSource mem = {kFixtureMp3, kFixtureMp3Len, 0};
    AMediaDataSource *ds = makeSource(&mem);
    AMediaExtractor *ex = AMediaExtractor_new();
    AMediaFormat *fmt;
    const char *mime = NULL;
    int32_t rate = 0, ch = 0;
    int64_t dur = 0;
    uint8_t buf[4096];
    long long n, total = 0;
    int count = 0, monotonic = 1, firstZero = 0, allSync = 1;
    int64_t prev = -1, firstTime = -1;

    check(ds && ex, "extractor and custom data source are created", NULL);
    check(AMediaExtractor_setDataSourceCustom(ex, ds) == AMEDIA_OK,
          "setDataSourceCustom reads the MP3 fixture", NULL);
    check(AMediaExtractor_getTrackCount(ex) == 1, "MP3 fixture has one track", NULL);
    fmt = AMediaExtractor_getTrackFormat(ex, 0);
    check(fmt && AMediaFormat_getString(fmt, "mime", &mime) && strcmp(mime, "audio/mpeg") == 0 &&
              AMediaFormat_getInt32(fmt, "sample-rate", &rate) && rate == 44100 &&
              AMediaFormat_getInt32(fmt, "channel-count", &ch) && ch == 1,
          "MP3 track format has mime audio/mpeg, 44.1 kHz, mono", NULL);
    check(fmt && AMediaFormat_getInt64(fmt, "durationUs", &dur) && dur > 530000 && dur < 570000,
          "MP3 duration comes from the parsed frames (21 frames, about 549 ms)", NULL);
    AMediaFormat_delete(fmt);

    fmt = AMediaExtractor_getFileFormat(ex);
    check(fmt && AMediaFormat_getString(fmt, "mime", &mime) && strcmp(mime, "audio/mpeg") == 0,
          "MP3 file format names the container", NULL);
    AMediaFormat_delete(fmt);

    check(AMediaExtractor_getSampleTrackIndex(ex) == -1 && AMediaExtractor_readSampleData(ex, buf, sizeof buf) == -1,
          "no sample before a track is selected", NULL);
    check(AMediaExtractor_selectTrack(ex, 0) == AMEDIA_OK, "selectTrack(0) selects the track", NULL);

    while ((n = AMediaExtractor_readSampleData(ex, buf, sizeof buf)) > 0) {
        int64_t tm = AMediaExtractor_getSampleTime(ex);
        if (count == 0) firstTime = tm;
        if (prev > tm) monotonic = 0;
        prev = tm;
        if (!(AMediaExtractor_getSampleFlags(ex) & 1)) allSync = 0;
        total += n;
        count++;
        if (!AMediaExtractor_advance(ex)) break;
    }
    firstZero = (firstTime == 0);
    checkInt(count == 21, "the extractor hands out all 21 MP3 frames", count, 21);
    checkInt(total == (long long)kFixtureMp3Len, "the frames add up to the fixture's bytes", (long)total,
             (long)kFixtureMp3Len);
    check(firstZero && monotonic && allSync && AMediaExtractor_getSampleTrackIndex(ex) == -1,
          "timestamps start at zero, rise, every frame is sync, and the stream ends", NULL);

    check(AMediaExtractor_seekTo(ex, 250000, 2) == AMEDIA_OK,
          "seekTo(250 ms, CLOSEST_SYNC) succeeds", NULL);
    {
        int64_t tm = AMediaExtractor_getSampleTime(ex);
        check(tm > 235000 && tm < 265000, "seek lands within one MP3 frame of 250 ms", NULL);
    }
    n = AMediaExtractor_readSampleData(ex, buf, sizeof buf);
    check(n > 0 && AMediaExtractor_advance(ex), "the sample at the seek point is readable", NULL);
    check(AMediaExtractor_unselectTrack(ex, 0) == AMEDIA_OK &&
              AMediaExtractor_getSampleTrackIndex(ex) == -1,
          "unselectTrack ends sample reads", NULL);
    AMediaDataSource_close(ds);
    check(mem.closed == 1, "AMediaDataSource_close calls the close callback", NULL);
    AMediaDataSource_delete(ds);
    check(AMediaExtractor_delete(ex) == AMEDIA_OK, "the extractor is freed", NULL);
}

/* ── part 4: extractor through path, fd and refusals ───────────────────── */

static void testExtractorSources(const char *scratch) {
    FILE *f = fopen(scratch, "wb");
    AMediaExtractor *ex;
    uint8_t junk[16] = {'n', 'o', 't', ' ', 'm', 'e', 'd', 'i', 'a', '!', 0, 1, 2, 3, 4, 5};
    MemSource jm = {junk, sizeof junk, 0};
    AMediaDataSource *ds;

    check(f && fwrite(kFixtureMp3, 1, kFixtureMp3Len, f) == kFixtureMp3Len && fclose(f) == 0,
          "the fixture is on disk for the path and fd tests", NULL);
    ex = AMediaExtractor_new();
    check(AMediaExtractor_setDataSource(ex, scratch) == AMEDIA_OK &&
              AMediaExtractor_getTrackCount(ex) == 1,
          "setDataSource(path) opens the MP3", NULL);
    AMediaExtractor_delete(ex);

    ex = AMediaExtractor_new();
    check(AMediaExtractor_setDataSource(ex, "http://example.invalid/a.mp3") == AMEDIA_ERROR_UNSUPPORTED &&
              AMediaExtractor_getTrackCount(ex) == 0,
          "setDataSource refuses a network URL honestly", NULL);
    AMediaExtractor_delete(ex);

    ds = makeSource(&jm);
    ex = AMediaExtractor_new();
    check(AMediaExtractor_setDataSourceCustom(ex, ds) == AMEDIA_ERROR_UNSUPPORTED &&
              AMediaExtractor_getTrackCount(ex) == 0,
          "an unknown container is refused, not guessed", NULL);
    AMediaExtractor_delete(ex);
    AMediaDataSource_delete(ds);

#if !defined(_WIN32)
    {
        int fd = open(scratch, O_RDONLY);
        ex = AMediaExtractor_new();
        check(fd >= 0 && AMediaExtractor_setDataSourceFd(ex, fd, 0, 0) == AMEDIA_OK &&
                  AMediaExtractor_getTrackCount(ex) == 1,
              "setDataSourceFd opens the MP3 from a file descriptor", NULL);
        AMediaExtractor_delete(ex);
        if (fd >= 0) close(fd);
    }
#endif
    remove(scratch);
}

/* ── part 5: WAV extractor and audio/raw pass-through decoder ──────────── */

static void testWavRaw(void) {
    MemSource mem = {g_wav, g_wavLen, 0};
    AMediaDataSource *ds = makeSource(&mem);
    AMediaExtractor *ex = AMediaExtractor_new();
    AMediaFormat *fmt, *outFmt;
    AMediaCodec *codec;
    uint8_t *got = (uint8_t *)malloc(g_wavLen);
    size_t gotLen = 0;
    uint8_t in[4096];
    long long n;
    int32_t rate = 0, ch = 0, pcm = 0, maxIn = 0;
    int64_t dur = 0, lastTime = 0;
    int gotFormat = 0, eos = 0, iter;

    check(ds && ex && AMediaExtractor_setDataSourceCustom(ex, ds) == AMEDIA_OK &&
              AMediaExtractor_getTrackCount(ex) == 1,
          "the WAV fixture parses into one track", NULL);
    fmt = AMediaExtractor_getTrackFormat(ex, 0);
    {
        const char *mime = NULL;
        check(fmt && AMediaFormat_getString(fmt, AMEDIAFORMAT_KEY_MIME, &mime) &&
                  strcmp(mime, "audio/raw") == 0 &&
                  AMediaFormat_getInt32(fmt, AMEDIAFORMAT_KEY_SAMPLE_RATE, &rate) && rate == 48000 &&
                  AMediaFormat_getInt32(fmt, AMEDIAFORMAT_KEY_CHANNEL_COUNT, &ch) && ch == 2 &&
                  AMediaFormat_getInt32(fmt, AMEDIAFORMAT_KEY_PCM_ENCODING, &pcm) && pcm == 2 &&
                  AMediaFormat_getInt64(fmt, AMEDIAFORMAT_KEY_DURATION, &dur) && dur == 10000 &&
                  AMediaFormat_getInt32(fmt, "max-input-size", &maxIn) && maxIn > 0,
              "WAV track format is audio/raw, 48 kHz stereo 16-bit, 10 ms", NULL);
    }
    check(AMediaExtractor_selectTrack(ex, 0) == AMEDIA_OK, "the WAV track is selected", NULL);

    codec = AMediaCodec_createDecoderByType("audio/raw");
    check(codec != NULL, "AMediaCodec_createDecoderByType(audio/raw) returns a codec", NULL);
    check(AMediaCodec_configure(codec, fmt, NULL, NULL, 0) == AMEDIA_OK &&
              AMediaCodec_start(codec) == AMEDIA_OK,
          "the audio/raw pass-through decoder configures and starts", NULL);
    AMediaFormat_delete(fmt);

    while ((n = AMediaExtractor_readSampleData(ex, in, sizeof in)) > 0) {
        long long idx = AMediaCodec_dequeueInputBuffer(codec, 0);
        size_t cap = 0;
        uint8_t *ib = idx >= 0 ? AMediaCodec_getInputBuffer(codec, (size_t)idx, &cap) : NULL;
        if (idx < 0 || !ib || cap < (size_t)n) break;
        memcpy(ib, in, (size_t)n);
        lastTime = AMediaExtractor_getSampleTime(ex);
        AMediaCodec_queueInputBuffer(codec, (size_t)idx, 0, (size_t)n, (uint64_t)lastTime,
                                     AMediaExtractor_getSampleFlags(ex));
        if (!AMediaExtractor_advance(ex)) break;
    }
    {
        long long idx = AMediaCodec_dequeueInputBuffer(codec, 0);
        if (idx >= 0)
            AMediaCodec_queueInputBuffer(codec, (size_t)idx, 0, 0, (uint64_t)lastTime + 10000,
                                         AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM);
    }
    for (iter = 0; iter < 64 && !eos; iter++) {
        AMediaCodecBufferInfo info;
        long long idx = AMediaCodec_dequeueOutputBuffer(codec, &info, 0);
        if (idx == AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED) {
            gotFormat = 1;
        } else if (idx >= 0) {
            size_t cap = 0;
            uint8_t *ob = AMediaCodec_getOutputBuffer(codec, (size_t)idx, &cap);
            if (ob && info.size > 0 && gotLen + (size_t)info.size <= g_wavLen)
                memcpy(got + gotLen, ob, (size_t)info.size);
            gotLen += (size_t)info.size;
            if (info.flags & AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM) eos = 1;
            AMediaCodec_releaseOutputBuffer(codec, (size_t)idx, false);
        }
    }
    check(gotFormat && eos, "the raw decoder reports the output format and EOS", NULL);
    checkInt(gotLen == g_wavLen - 44, "the raw decoder returns every PCM byte unchanged",
             (long)gotLen, (long)(g_wavLen - 44));
    check(memcmp(got, g_wav + 44, g_wavLen - 44) == 0,
          "the decoded raw bytes equal the WAV data chunk", NULL);

    outFmt = AMediaCodec_getOutputFormat(codec);
    {
        const char *mime = NULL;
        check(outFmt && AMediaFormat_getString(outFmt, AMEDIAFORMAT_KEY_MIME, &mime) &&
                  strcmp(mime, "audio/raw") == 0,
              "the raw decoder's output format names audio/raw", NULL);
    }
    AMediaFormat_delete(outFmt);

    check(AMediaCodec_stop(codec) == AMEDIA_OK && AMediaCodec_start(codec) == AMEDIA_OK &&
              AMediaCodec_dequeueInputBuffer(codec, 0) >= 0,
          "a stopped codec restarts and hands out input buffers again", NULL);
    check(AMediaCodec_delete(codec) == AMEDIA_OK, "the raw decoder is freed", NULL);
    AMediaDataSource_delete(ds);
    AMediaExtractor_delete(ex);
    free(got);
}

/* ── part 6: MP3 extractor + audio/mpeg software decoder ───────────────── */

static void testMp3Decode(void) {
    MemSource mem = {kFixtureMp3, kFixtureMp3Len, 0};
    AMediaDataSource *ds = makeSource(&mem);
    AMediaExtractor *ex = AMediaExtractor_new();
    AMediaCodec *codec;
    AMediaFormat *fmt, *inFmt, *outFmt;
    uint8_t *pcm = (uint8_t *)malloc(300000);
    size_t pcmLen = 0;
    int gotFormat = 0, eos = 0, iter, mono = 1, peakOk = 0;
    int32_t rate = 0, ch = 0, pcmEnc = 0;
    int64_t dur = 0, prevTime = -1;
    const char *mime = NULL;
    char *name = NULL;
    uint8_t in[4096];
    long long n;
    int64_t lastTime = 0;

    check(ds && ex && pcm && AMediaExtractor_setDataSourceCustom(ex, ds) == AMEDIA_OK &&
              AMediaExtractor_selectTrack(ex, 0) == AMEDIA_OK,
          "the MP3 fixture loads and selects its track", NULL);
    fmt = AMediaExtractor_getTrackFormat(ex, 0);
    codec = AMediaCodec_createDecoderByType("audio/mpeg");
    check(codec != NULL, "AMediaCodec_createDecoderByType(audio/mpeg) returns a codec", NULL);
    check(AMediaCodec_configure(codec, fmt, NULL, NULL, 0) == AMEDIA_OK &&
              AMediaCodec_start(codec) == AMEDIA_OK,
          "the audio/mpeg software decoder configures and starts", NULL);
    inFmt = AMediaCodec_getInputFormat(codec);
    check(inFmt && AMediaFormat_getString(inFmt, AMEDIAFORMAT_KEY_MIME, &mime) &&
              strcmp(mime, "audio/mpeg") == 0,
          "getInputFormat reports the configured audio/mpeg format", NULL);
    AMediaFormat_delete(inFmt);
    check(AMediaCodec_getName(codec, &name) == AMEDIA_OK && name && strstr(name, "mpeg"),
          "getName returns the codec's own name", NULL);
    AMediaCodec_releaseName(codec, name);
    AMediaFormat_delete(fmt);

    while ((n = AMediaExtractor_readSampleData(ex, in, sizeof in)) > 0) {
        long long idx = AMediaCodec_dequeueInputBuffer(codec, 0);
        size_t cap = 0;
        uint8_t *ib = idx >= 0 ? AMediaCodec_getInputBuffer(codec, (size_t)idx, &cap) : NULL;
        if (idx < 0 || !ib || cap < (size_t)n) break;
        memcpy(ib, in, (size_t)n);
        lastTime = AMediaExtractor_getSampleTime(ex);
        AMediaCodec_queueInputBuffer(codec, (size_t)idx, 0, (size_t)n, (uint64_t)lastTime,
                                     AMediaExtractor_getSampleFlags(ex));
        if (!AMediaExtractor_advance(ex)) break;
    }
    {
        long long idx = AMediaCodec_dequeueInputBuffer(codec, 0);
        if (idx >= 0)
            AMediaCodec_queueInputBuffer(codec, (size_t)idx, 0, 0, (uint64_t)lastTime + 30000,
                                         AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM);
    }

    for (iter = 0; iter < 200 && !eos; iter++) {
        AMediaCodecBufferInfo info;
        long long idx = AMediaCodec_dequeueOutputBuffer(codec, &info, 0);
        if (idx == AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED) {
            gotFormat = 1;
        } else if (idx >= 0) {
            size_t cap = 0;
            uint8_t *ob = AMediaCodec_getOutputBuffer(codec, (size_t)idx, &cap);
            if (ob && info.size > 0 && pcmLen + (size_t)info.size <= 300000) {
                if (prevTime >= 0 && info.presentationTimeUs < prevTime) mono = 0;
                prevTime = info.presentationTimeUs;
                memcpy(pcm + pcmLen, ob, (size_t)info.size);
                pcmLen += (size_t)info.size;
            }
            if (info.flags & AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM) eos = 1;
            AMediaCodec_releaseOutputBuffer(codec, (size_t)idx, false);
        }
    }
    check(gotFormat && eos, "the MP3 decoder reports output format changed and an EOS buffer", NULL);
    {
        long i, frames = (long)(pcmLen / 4);
        long maxAbs = 0;
        const int16_t *s = (const int16_t *)pcm;
        for (i = 0; i < frames * 2; i++) {
            long v = s[i] < 0 ? -(long)s[i] : (long)s[i];
            if (v > maxAbs) maxAbs = v;
        }
        peakOk = maxAbs > 1000;
        check(pcmLen > (size_t)(48000 * 4 * 0.4) && pcmLen < (size_t)(48000 * 4 * 0.6),
              "0.5 s of 44.1 kHz mono MP3 becomes about 0.5 s of 48 kHz stereo PCM", NULL);
        check(peakOk && mono, "the decoded PCM carries the sine wave and rising timestamps", NULL);
    }
    outFmt = AMediaCodec_getOutputFormat(codec);
    check(outFmt && AMediaFormat_getString(outFmt, AMEDIAFORMAT_KEY_MIME, &mime) &&
              strcmp(mime, "audio/raw") == 0 &&
              AMediaFormat_getInt32(outFmt, AMEDIAFORMAT_KEY_SAMPLE_RATE, &rate) && rate == 48000 &&
              AMediaFormat_getInt32(outFmt, AMEDIAFORMAT_KEY_CHANNEL_COUNT, &ch) && ch == 2 &&
              AMediaFormat_getInt32(outFmt, AMEDIAFORMAT_KEY_PCM_ENCODING, &pcmEnc) && pcmEnc == 2 &&
              AMediaFormat_getInt64(outFmt, AMEDIAFORMAT_KEY_DURATION, &dur) && dur > 400000,
          "the decoder's output format is 48 kHz stereo 16-bit raw PCM", NULL);
    AMediaFormat_delete(outFmt);

    {
        AMediaCodecOnAsyncNotifyCallback cb;
        memset(&cb, 0, sizeof cb);
        check(AMediaCodec_setAsyncNotifyCallback(codec, cb, NULL) == AMEDIA_ERROR_UNSUPPORTED,
              "async mode answers unsupported honestly", NULL);
    }
    check(AMediaCodec_delete(codec) == AMEDIA_OK, "the MP3 decoder is freed", NULL);
    AMediaDataSource_delete(ds);
    AMediaExtractor_delete(ex);
    free(pcm);
}

/* ── part 7: the refusals ──────────────────────────────────────────────── */

static void testRefusals(void) {
    AMediaFormat *fmt = AMediaFormat_new();
    AMediaCodec *codec;
    AImageReader *reader = (AImageReader *)0x1;
    AMediaExtractor *ex = AMediaExtractor_new();
    uint8_t uuid[16];
    memset(uuid, 0x10, sizeof uuid);

    AMediaFormat_setString(fmt, AMEDIAFORMAT_KEY_MIME, "video/avc");
    codec = AMediaCodec_createDecoderByType("video/avc");
    check(codec == NULL, "there is no video/avc decoder (no hardware codec)", NULL);
    check(AMediaCodec_createEncoderByType("audio/mpeg") == NULL,
          "there is no encoder of any mime", NULL);

    codec = AMediaCodec_createDecoderByType("audio/mpeg");
    check(codec && AMediaCodec_configure(codec, fmt, NULL, NULL, 1) == AMEDIA_ERROR_UNSUPPORTED,
          "configure with the encode flag answers unsupported", NULL);
    AMediaCodec_delete(codec);
    AMediaFormat_delete(fmt);

    check(AMediaMuxer_new(-1, 0) == NULL, "AMediaMuxer_new refuses to pretend it can write MP4", NULL);
    check(!AMediaDrm_isCryptoSchemeSupported(uuid, "video/mp4") && AMediaDrm_createByUUID(uuid) == NULL,
          "DRM answers false/null (no Widevine on this device)", NULL);
    check(AMediaDrm_openSession(NULL, NULL) == AMEDIA_ERROR_INVALID_OBJECT,
          "DRM calls on a null handle answer invalid object", NULL);
    check(!AMediaCrypto_isCryptoSchemeSupported(uuid) &&
              AMediaCrypto_new(uuid, NULL, 0) == NULL,
          "AMediaCrypto is unsupported", NULL);
    check(AImageReader_new(640, 480, 1, 4, &reader) == AMEDIA_ERROR_UNSUPPORTED && reader == NULL,
          "AImageReader_new answers unsupported with a null out pointer", NULL);
    check(AMediaExtractor_seekTo(ex, 0, 0) == AMEDIA_ERROR_INVALID_OPERATION,
          "seeking an extractor with no source is an invalid operation", NULL);
    AMediaExtractor_delete(ex);
}

int main(int argc, char **argv) {
    const char *scratch = argc > 1 ? argv[1] : "mediandk_fixture.tmp";
    buildWav();
    testFormat();
    testCryptoInfo();
    testExtractorMp3();
    testExtractorSources(scratch);
    testWavRaw();
    testMp3Decode();
    testRefusals();
    if (failures == 0) {
        printf("SUCCESS: every MediaNDK check passed\n");
        return 0;
    }
    printf("%d MediaNDK check(s) failed\n", failures);
    return 1;
}
