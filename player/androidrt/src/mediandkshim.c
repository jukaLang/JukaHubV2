/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* mediandkshim.c — libmediandk.so: the Android NDK media library for NDK apps.
 *
 * Android has no hardware codec the runtime can drive (no Cedar/VPU ioctl
 * interface that is portable to the handheld's kernel), and the NDK's
 * MediaCodec is a hardware-codec client on a real device. What this shim does
 * instead is honest and useful on the CPU:
 *
 *   AMediaFormat          complete typed key/value format (the API every NDK
 *                         media client uses even when it brings its own codec)
 *   AMediaExtractor       real demuxer for RIFF/WAVE PCM and MPEG audio
 *                         (MPEG-1/2/2.5 Layer I-III frame parser, ID3v2 skip);
 *                         every sample is handed out with its own timestamp
 *   AMediaCodec           software decoder for audio/mpeg (the runtime's
 *                         dr_mp3 decoder, src/mp3dec.c, resampled to 48 kHz
 *                         stereo s16) and audio/raw PCM pass-through; the full
 *                         input/dequeue/queue/dequeueOutputFormat/buffer/EOS
 *                         state machine a native player drives
 *   AMediaDataSource      real callback wrapper, which the extractor reads
 *   AMediaCodecCryptoInfo real object for the API's data fields
 *
 * Everything the runtime cannot do honestly fails with the platform's own
 * error code and one log line, never a fake success:
 *
 *   - video/audio decoders other than the two above (video/avc, audio/mp4a-latm,
 *     ...) have no AMediaCodec at all: createDecoderByType returns NULL, which
 *     is what a real device without that codec returns and makes a player fall
 *     back or report unsupported
 *   - encoders, input surfaces, async notify callbacks and secure input are
 *     AMEDIA_ERROR_UNSUPPORTED
 *   - AMediaMuxer (MP4/WebM/3GPP writing) is not supported
 *   - AMediaDrm / AMediaCrypto (Widevine/ClearKey) answer unsupported/false;
 *     no DRM keys exist on this device
 *   - AImageReader / AImage (camera/GPU image planes) answer unsupported
 *   - extractor containers other than WAV and MP3 (MP4/MKV/Ogg/FLAC) are
 *     refused with AMEDIA_ERROR_UNSUPPORTED
 *
 * The exported data symbols (AMEDIAFORMAT_KEY_*, AMEDIACODEC_KEY_*,
 * AMediaCodecInfo_FEATURE_*) live in mediandkkeys.inc, generated from AOSP's
 * frameworks/av/media/ndk sources: a library that reads a key through the
 * variable (rather than the old macro) imports that symbol directly.
 *
 * ABI notes: the types and function declarations below are spelled the way
 * media/NdkMedia*.h declares them for API 21–33; structs a caller passes by
 * pointer (AMediaCodecBufferInfo, AMediaDrmByteArray, ...) match the NDK
 * layout byte for byte.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/types.h>

#if defined(_WIN32)
typedef long long apak_off64_t;
typedef long long apak_ssize_t;
#else
#include <fcntl.h>
#include <unistd.h>
typedef off64_t apak_off64_t;
typedef ssize_t apak_ssize_t;
#endif

#include "actbridge.h" /* ANDROIDRT_EXPORT */
#include "mp3dec.h"    /* apak_mp3Decode: audio/mpeg -> 48 kHz stereo s16 */

#define MLog(...) fprintf(stderr, "[androidrt][media] mediandk: " __VA_ARGS__)

/* ── once-per-message log slots ────────────────────────────────────────── */

enum {
    ONCE_DECODER_MISSING = 0,
    ONCE_ENCODER_MISSING,
    ONCE_ASYNC_UNSUPPORTED,
    ONCE_SECURE_UNSUPPORTED,
    ONCE_SURFACE_UNSUPPORTED,
    ONCE_ENCODER_SURFACE,
    ONCE_SIGNAL_EOS,
    ONCE_EXTRACTOR_CONTAINER,
    ONCE_EXTRACTOR_IO,
    ONCE_EXTRACTOR_BIG,
    ONCE_EXTRACTOR_BUFFER_SMALL,
    ONCE_WAV_UNSUPPORTED,
    ONCE_MP3_EMPTY,
    ONCE_MPEG_BAD_STREAM,
    ONCE_MPEG_TOO_BIG,
    ONCE_MUXER,
    ONCE_DRM,
    ONCE_CRYPTO,
    ONCE_IMAGEREADER,
    ONCE_DATASOURCE_URI,
    ONCE_DATASOURCE_BAD,
    ONCE_SEEK_END
};

static unsigned long long g_once;

static void onceLog(int bit, const char *fmt, ...) {
    va_list ap;
    if (bit < 0 || bit >= 64 || (g_once & (1ULL << bit))) return;
    g_once |= 1ULL << bit;
    fprintf(stderr, "[androidrt][media] mediandk: ");
    va_start(ap, fmt);
    vfprintf(stderr, fmt, ap);
    va_end(ap);
    fputc('\n', stderr);
}

/* ── libmediandk's exported key strings (data symbols) ─────────────────── */

#include "mediandkkeys.inc"

/* ── ABI types (media/NdkMedia*.h) ─────────────────────────────────────── */

typedef enum {
    AMEDIA_OK = 0,
    AMEDIACODEC_ERROR_INSUFFICIENT_RESOURCE = 1100,
    AMEDIACODEC_ERROR_RECLAIMED = 1101,
    AMEDIA_ERROR_BASE = -10000,
    AMEDIA_ERROR_UNKNOWN = AMEDIA_ERROR_BASE,
    AMEDIA_ERROR_MALFORMED = AMEDIA_ERROR_BASE - 1,
    AMEDIA_ERROR_UNSUPPORTED = AMEDIA_ERROR_BASE - 2,
    AMEDIA_ERROR_INVALID_OBJECT = AMEDIA_ERROR_BASE - 3,
    AMEDIA_ERROR_INVALID_PARAMETER = AMEDIA_ERROR_BASE - 4,
    AMEDIA_ERROR_INVALID_OPERATION = AMEDIA_ERROR_BASE - 5,
    AMEDIA_ERROR_END_OF_STREAM = AMEDIA_ERROR_BASE - 6,
    AMEDIA_ERROR_IO = AMEDIA_ERROR_BASE - 7,
    AMEDIA_ERROR_WOULD_BLOCK = AMEDIA_ERROR_BASE - 8,
    AMEDIA_DRM_ERROR_BASE = -20000,
    AMEDIA_DRM_NOT_PROVISIONED = AMEDIA_DRM_ERROR_BASE - 1,
    AMEDIA_DRM_RESOURCE_BUSY = AMEDIA_DRM_ERROR_BASE - 2,
    AMEDIA_DRM_DEVICE_REVOKED = AMEDIA_DRM_ERROR_BASE - 3,
    AMEDIA_DRM_SHORT_BUFFER = AMEDIA_DRM_ERROR_BASE - 4,
    AMEDIA_DRM_SESSION_NOT_OPENED = AMEDIA_DRM_ERROR_BASE - 5,
    AMEDIA_DRM_TAMPER_DETECTED = AMEDIA_DRM_ERROR_BASE - 6,
    AMEDIA_DRM_VERIFY_FAILED = AMEDIA_DRM_ERROR_BASE - 7,
    AMEDIA_DRM_NEED_KEY = AMEDIA_DRM_ERROR_BASE - 8,
    AMEDIA_DRM_LICENSE_EXPIRED = AMEDIA_DRM_ERROR_BASE - 9,
    AMEDIA_IMGREADER_ERROR_BASE = -30000,
    AMEDIA_IMGREADER_NO_BUFFER_AVAILABLE = AMEDIA_IMGREADER_ERROR_BASE - 1,
    AMEDIA_IMGREADER_MAX_IMAGES_ACQUIRED = AMEDIA_IMGREADER_ERROR_BASE - 2,
    AMEDIA_IMGREADER_CANNOT_LOCK_IMAGE = AMEDIA_IMGREADER_ERROR_BASE - 3,
    AMEDIA_IMGREADER_CANNOT_UNLOCK_IMAGE = AMEDIA_IMGREADER_ERROR_BASE - 4,
    AMEDIA_IMGREADER_IMAGE_NOT_LOCKED = AMEDIA_IMGREADER_ERROR_BASE - 5
} media_status_t;

enum {
    AMEDIACODEC_BUFFER_FLAG_KEY_FRAME = 1,
    AMEDIACODEC_BUFFER_FLAG_CODEC_CONFIG = 2,
    AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM = 4,
    AMEDIACODEC_BUFFER_FLAG_PARTIAL_FRAME = 8
};
enum {
    AMEDIACODEC_CONFIGURE_FLAG_ENCODE = 1,
    AMEDIACODEC_INFO_OUTPUT_BUFFERS_CHANGED = -3,
    AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED = -2,
    AMEDIACODEC_INFO_TRY_AGAIN_LATER = -1
};
enum {
    AMEDIAEXTRACTOR_SEEK_PREVIOUS_SYNC,
    AMEDIAEXTRACTOR_SEEK_NEXT_SYNC,
    AMEDIAEXTRACTOR_SEEK_CLOSEST_SYNC
};
enum {
    AMEDIAEXTRACTOR_SAMPLE_FLAG_SYNC = 1,
    AMEDIAEXTRACTOR_SAMPLE_FLAG_ENCRYPTED = 2
};

/* Opaque pointers from other NDK headers (a caller only passes them through).
 * ANativeWindow comes from actbridge.h (typedef void ANativeWindow). */
typedef struct AHardwareBuffer AHardwareBuffer;
typedef struct AMediaFormat AMediaFormat;
typedef struct AMediaCodec AMediaCodec;
typedef struct AMediaCodecCryptoInfo AMediaCodecCryptoInfo;
typedef struct AMediaExtractor AMediaExtractor;
typedef struct AMediaMuxer AMediaMuxer;
typedef struct AMediaDrm AMediaDrm;
typedef struct AMediaCrypto AMediaCrypto;
typedef struct AMediaDataSource AMediaDataSource;
typedef struct AImageReader AImageReader;
typedef struct AImage AImage;

typedef uint8_t AMediaUUID[16];

typedef struct AMediaCodecBufferInfo {
    int32_t offset;
    int32_t size;
    int64_t presentationTimeUs;
    uint32_t flags;
} AMediaCodecBufferInfo;

typedef enum {
    AMEDIACODECRYPTOINFO_MODE_CLEAR = 0,
    AMEDIACODECRYPTOINFO_MODE_AES_CTR = 1,
    AMEDIACODECRYPTOINFO_MODE_AES_WV = 2,
    AMEDIACODECRYPTOINFO_MODE_AES_CBC = 3
} cryptoinfo_mode_t;

typedef struct {
    int32_t encryptBlocks;
    int32_t skipBlocks;
} cryptoinfo_pattern_t;

typedef void (*AMediaCodecOnAsyncInputAvailable)(AMediaCodec *codec, void *userdata, int32_t index);
typedef void (*AMediaCodecOnAsyncOutputAvailable)(AMediaCodec *codec, void *userdata, int32_t index,
                                                 AMediaCodecBufferInfo *bufferInfo);
typedef void (*AMediaCodecOnAsyncFormatChanged)(AMediaCodec *codec, void *userdata,
                                                AMediaFormat *format);
typedef void (*AMediaCodecOnAsyncError)(AMediaCodec *codec, void *userdata, media_status_t error,
                                        int32_t actionCode, const char *detail);
typedef struct AMediaCodecOnAsyncNotifyCallback {
    AMediaCodecOnAsyncInputAvailable onAsyncInputAvailable;
    AMediaCodecOnAsyncOutputAvailable onAsyncOutputAvailable;
    AMediaCodecOnAsyncFormatChanged onAsyncFormatChanged;
    AMediaCodecOnAsyncError onAsyncError;
} AMediaCodecOnAsyncNotifyCallback;
typedef void (*AMediaCodecOnFrameRendered)(AMediaCodec *codec, void *userdata,
                                           int64_t mediaTimeUs, int64_t systemNano);

typedef struct AMediaDrmByteArray {
    const uint8_t *ptr;
    size_t length;
} AMediaDrmByteArray;
typedef AMediaDrmByteArray AMediaDrmSessionId;
typedef AMediaDrmByteArray AMediaDrmScope;
typedef AMediaDrmByteArray AMediaDrmKeySetId;
typedef AMediaDrmByteArray AMediaDrmSecureStop;
typedef AMediaDrmByteArray AMediaDrmKeyId;
typedef enum AMediaDrmEventType {
    EVENT_PROVISION_REQUIRED = 1,
    EVENT_KEY_REQUIRED = 2,
    EVENT_KEY_EXPIRED = 3,
    EVENT_VENDOR_DEFINED = 4,
    EVENT_SESSION_RECLAIMED = 5
} AMediaDrmEventType;
typedef enum AMediaDrmKeyType {
    KEY_TYPE_STREAMING = 1,
    KEY_TYPE_OFFLINE = 2,
    KEY_TYPE_RELEASE = 3
} AMediaDrmKeyType;
typedef enum AMediaDrmKeyRequestType {
    KEY_REQUEST_TYPE_INITIAL,
    KEY_REQUEST_TYPE_RENEWAL,
    KEY_REQUEST_TYPE_RELEASE,
    KEY_REQUEST_TYPE_NONE,
    KEY_REQUEST_TYPE_UPDATE
} AMediaDrmKeyRequestType;
typedef struct AMediaDrmKeyValuePair {
    const char *mKey;
    const char *mValue;
} AMediaDrmKeyValue;
typedef enum AMediaKeyStatusType {
    KEY_STATUS_TYPE_USABLE,
    KEY_STATUS_TYPE_EXPIRED,
    KEY_STATUS_TYPE_OUTPUTNOTALLOWED,
    KEY_STATUS_TYPE_STATUSPENDING,
    KEY_STATUS_TYPE_INTERNALERROR
} AMediaDrmKeyStatusType;
typedef struct AMediaDrmKeyStatus {
    AMediaDrmKeyId keyId;
    AMediaDrmKeyStatusType keyType;
} AMediaDrmKeyStatus;
typedef void (*AMediaDrmEventListener)(AMediaDrm *, const AMediaDrmSessionId *sessionId,
                                       AMediaDrmEventType eventType, int extra,
                                       const uint8_t *data, size_t dataSize);
typedef void (*AMediaDrmExpirationUpdateListener)(AMediaDrm *,
                                                 const AMediaDrmSessionId *sessionId,
                                                 int64_t expiryTimeInMS);
typedef void (*AMediaDrmKeysChangeListener)(AMediaDrm *,
                                            const AMediaDrmSessionId *sessionId,
                                            const AMediaDrmKeyStatus *keyStatus,
                                            size_t numKeys, bool hasNewUsableKey);
typedef struct AMediaDrmKeyStatusList {
    const AMediaDrmKeyStatus *keyStatus;
    size_t numKeys;
} AMediaDrmKeyStatusList;
typedef struct PsshEntry {
    AMediaUUID uuid;
    size_t datalen;
    void *data;
} PsshEntry;
typedef struct PsshInfo {
    size_t numentries;
    PsshEntry entries[0];
} PsshInfo;
typedef struct AImageCropRect {
    int32_t left;
    int32_t top;
    int32_t right;
    int32_t bottom;
} AImageCropRect;
typedef struct AImageReader_ImageListener {
    void *context;
    void (*onImageAvailable)(void *context, AImageReader *reader);
} AImageReader_ImageListener;
typedef struct AImageReader_BufferRemovedListener {
    void *context;
    void (*onBufferRemoved)(void *context, AImageReader *reader, AHardwareBuffer *buffer);
} AImageReader_BufferRemovedListener;

/* ── AMediaFormat ──────────────────────────────────────────────────────── */

#define FMT_MAGIC 0x414D464Du
enum { FMT_INT32, FMT_INT64, FMT_FLOAT, FMT_DOUBLE, FMT_SIZE, FMT_STRING, FMT_BUFFER, FMT_RECT };

typedef struct FmtEntry {
    char *name;
    int type;
    int32_t i32;
    int64_t i64;
    float f32;
    double f64;
    size_t sz;
    int32_t rect[4];
    char *str;
    uint8_t *buf;
    size_t bufLen;
} FmtEntry;

struct AMediaFormat {
    uint32_t magic;
    FmtEntry *items;
    int count;
    int cap;
    char *strBuf;
};

static char *dupStr(const char *s) {
    size_t n;
    char *p;
    if (!s) s = "";
    n = strlen(s) + 1;
    p = (char *)malloc(n);
    if (p) memcpy(p, s, n);
    return p;
}

static void fmtFreeValue(FmtEntry *e) {
    free(e->str);
    free(e->buf);
    e->str = NULL;
    e->buf = NULL;
    e->bufLen = 0;
}

static FmtEntry *fmtFind(AMediaFormat *f, const char *name) {
    int i;
    if (!f || f->magic != FMT_MAGIC || !name) return NULL;
    for (i = 0; i < f->count; i++) {
        if (strcmp(f->items[i].name, name) == 0) return &f->items[i];
    }
    return NULL;
}

static FmtEntry *fmtReplace(AMediaFormat *f, const char *name, int type) {
    FmtEntry *e;
    if (!f || f->magic != FMT_MAGIC || !name) return NULL;
    e = fmtFind(f, name);
    if (e) {
        fmtFreeValue(e);
        e->i32 = 0;
        e->i64 = 0;
        e->f32 = 0;
        e->f64 = 0;
        e->sz = 0;
        memset(e->rect, 0, sizeof e->rect);
        e->type = type;
        return e;
    }
    if (f->count >= f->cap) {
        int want = f->cap ? f->cap * 2 : 8;
        FmtEntry *grown = (FmtEntry *)realloc(f->items, sizeof(FmtEntry) * (size_t)want);
        if (!grown) return NULL;
        f->items = grown;
        f->cap = want;
    }
    e = &f->items[f->count];
    memset(e, 0, sizeof *e);
    e->name = dupStr(name);
    if (!e->name) return NULL;
    e->type = type;
    f->count++;
    return e;
}

static void fmtInvalidateString(AMediaFormat *f) {
    free(f->strBuf);
    f->strBuf = NULL;
}

ANDROIDRT_EXPORT AMediaFormat *AMediaFormat_new(void) {
    AMediaFormat *f = (AMediaFormat *)calloc(1, sizeof *f);
    if (!f) return NULL;
    f->magic = FMT_MAGIC;
    return f;
}

ANDROIDRT_EXPORT media_status_t AMediaFormat_delete(AMediaFormat *f) {
    int i;
    if (!f) return AMEDIA_OK;
    if (f->magic != FMT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    for (i = 0; i < f->count; i++) {
        free(f->items[i].name);
        fmtFreeValue(&f->items[i]);
    }
    free(f->items);
    free(f->strBuf);
    f->magic = 0;
    free(f);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT void AMediaFormat_setInt32(AMediaFormat *f, const char *name, int32_t value) {
    FmtEntry *e = fmtReplace(f, name, FMT_INT32);
    if (e) {
        e->i32 = value;
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT void AMediaFormat_setInt64(AMediaFormat *f, const char *name, int64_t value) {
    FmtEntry *e = fmtReplace(f, name, FMT_INT64);
    if (e) {
        e->i64 = value;
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT void AMediaFormat_setFloat(AMediaFormat *f, const char *name, float value) {
    FmtEntry *e = fmtReplace(f, name, FMT_FLOAT);
    if (e) {
        e->f32 = value;
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT void AMediaFormat_setDouble(AMediaFormat *f, const char *name, double value) {
    FmtEntry *e = fmtReplace(f, name, FMT_DOUBLE);
    if (e) {
        e->f64 = value;
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT void AMediaFormat_setSize(AMediaFormat *f, const char *name, size_t value) {
    FmtEntry *e = fmtReplace(f, name, FMT_SIZE);
    if (e) {
        e->sz = value;
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT void AMediaFormat_setString(AMediaFormat *f, const char *name, const char *value) {
    FmtEntry *e = fmtReplace(f, name, FMT_STRING);
    if (e) {
        e->str = dupStr(value);
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT void AMediaFormat_setBuffer(AMediaFormat *f, const char *name, const void *data,
                                            size_t size) {
    FmtEntry *e = fmtReplace(f, name, FMT_BUFFER);
    if (e) {
        if (data && size) {
            e->buf = (uint8_t *)malloc(size);
            if (e->buf) {
                memcpy(e->buf, data, size);
                e->bufLen = size;
            }
        }
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT void AMediaFormat_setRect(AMediaFormat *f, const char *name, int32_t left,
                                           int32_t top, int32_t right, int32_t bottom) {
    FmtEntry *e = fmtReplace(f, name, FMT_RECT);
    if (e) {
        e->rect[0] = left;
        e->rect[1] = top;
        e->rect[2] = right;
        e->rect[3] = bottom;
        fmtInvalidateString(f);
    }
}

ANDROIDRT_EXPORT bool AMediaFormat_getInt32(AMediaFormat *f, const char *name, int32_t *out) {
    FmtEntry *e = fmtFind(f, name);
    if (!e || e->type != FMT_INT32) return false;
    if (out) *out = e->i32;
    return true;
}

ANDROIDRT_EXPORT bool AMediaFormat_getInt64(AMediaFormat *f, const char *name, int64_t *out) {
    FmtEntry *e = fmtFind(f, name);
    if (!e) return false;
    if (e->type == FMT_INT64) {
        if (out) *out = e->i64;
        return true;
    }
    if (e->type == FMT_INT32) { /* Android's AMessage widens a 32-bit value */
        if (out) *out = e->i32;
        return true;
    }
    return false;
}

ANDROIDRT_EXPORT bool AMediaFormat_getFloat(AMediaFormat *f, const char *name, float *out) {
    FmtEntry *e = fmtFind(f, name);
    if (!e || e->type != FMT_FLOAT) return false;
    if (out) *out = e->f32;
    return true;
}

ANDROIDRT_EXPORT bool AMediaFormat_getDouble(AMediaFormat *f, const char *name, double *out) {
    FmtEntry *e = fmtFind(f, name);
    if (!e || e->type != FMT_DOUBLE) return false;
    if (out) *out = e->f64;
    return true;
}

ANDROIDRT_EXPORT bool AMediaFormat_getSize(AMediaFormat *f, const char *name, size_t *out) {
    FmtEntry *e = fmtFind(f, name);
    if (!e || e->type != FMT_SIZE) return false;
    if (out) *out = e->sz;
    return true;
}

ANDROIDRT_EXPORT bool AMediaFormat_getString(AMediaFormat *f, const char *name, const char **out) {
    FmtEntry *e = fmtFind(f, name);
    if (!e || e->type != FMT_STRING || !e->str) return false;
    if (out) *out = e->str;
    return true;
}

ANDROIDRT_EXPORT bool AMediaFormat_getBuffer(AMediaFormat *f, const char *name, void **data,
                                             size_t *size) {
    FmtEntry *e = fmtFind(f, name);
    if (!e || e->type != FMT_BUFFER) return false;
    if (data) *data = e->buf;
    if (size) *size = e->bufLen;
    return true;
}

ANDROIDRT_EXPORT bool AMediaFormat_getRect(AMediaFormat *f, const char *name, int32_t *left,
                                           int32_t *top, int32_t *right, int32_t *bottom) {
    FmtEntry *e = fmtFind(f, name);
    if (!e || e->type != FMT_RECT) return false;
    if (left) *left = e->rect[0];
    if (top) *top = e->rect[1];
    if (right) *right = e->rect[2];
    if (bottom) *bottom = e->rect[3];
    return true;
}

ANDROIDRT_EXPORT void AMediaFormat_clear(AMediaFormat *f) {
    int i;
    if (!f || f->magic != FMT_MAGIC) return;
    for (i = 0; i < f->count; i++) {
        free(f->items[i].name);
        fmtFreeValue(&f->items[i]);
    }
    f->count = 0;
    fmtInvalidateString(f);
}

ANDROIDRT_EXPORT media_status_t AMediaFormat_copy(AMediaFormat *to, AMediaFormat *from) {
    int i;
    if (!to || !from || to->magic != FMT_MAGIC || from->magic != FMT_MAGIC)
        return AMEDIA_ERROR_INVALID_PARAMETER;
    if (to == from) return AMEDIA_OK;
    AMediaFormat_clear(to);
    for (i = 0; i < from->count; i++) {
        FmtEntry *s = &from->items[i];
        switch (s->type) {
        case FMT_INT32: AMediaFormat_setInt32(to, s->name, s->i32); break;
        case FMT_INT64: AMediaFormat_setInt64(to, s->name, s->i64); break;
        case FMT_FLOAT: AMediaFormat_setFloat(to, s->name, s->f32); break;
        case FMT_DOUBLE: AMediaFormat_setDouble(to, s->name, s->f64); break;
        case FMT_SIZE: AMediaFormat_setSize(to, s->name, s->sz); break;
        case FMT_STRING: AMediaFormat_setString(to, s->name, s->str ? s->str : ""); break;
        case FMT_BUFFER: AMediaFormat_setBuffer(to, s->name, s->buf, s->bufLen); break;
        case FMT_RECT:
            AMediaFormat_setRect(to, s->name, s->rect[0], s->rect[1], s->rect[2], s->rect[3]);
            break;
        }
    }
    return AMEDIA_OK;
}

/* ── AMediaFormat_toString ─────────────────────────────────────────────── */

typedef struct StrBuf {
    char *p;
    size_t len;
    size_t cap;
    int oom;
} StrBuf;

static void sbAddN(StrBuf *b, const char *s, size_t n) {
    if (b->oom) return;
    if (b->len + n + 1 > b->cap) {
        size_t want = b->cap ? b->cap * 2 : 128;
        char *grown;
        while (want < b->len + n + 1) want *= 2;
        grown = (char *)realloc(b->p, want);
        if (!grown) {
            b->oom = 1;
            return;
        }
        b->p = grown;
        b->cap = want;
    }
    memcpy(b->p + b->len, s, n);
    b->len += n;
    b->p[b->len] = '\0';
}

static void sbAdd(StrBuf *b, const char *s) { sbAddN(b, s, strlen(s)); }

static void sbAddf(StrBuf *b, const char *fmt, ...) {
    char tmp[256];
    va_list ap;
    int n;
    if (b->oom) return;
    va_start(ap, fmt);
    n = vsnprintf(tmp, sizeof tmp, fmt, ap);
    va_end(ap);
    if (n < 0) return;
    if ((size_t)n < sizeof tmp) {
        sbAddN(b, tmp, (size_t)n);
    } else {
        char *big = (char *)malloc((size_t)n + 1);
        if (!big) {
            b->oom = 1;
            return;
        }
        va_start(ap, fmt);
        vsnprintf(big, (size_t)n + 1, fmt, ap);
        va_end(ap);
        sbAddN(b, big, (size_t)n);
        free(big);
    }
}

static void sbAddQuoted(StrBuf *b, const char *s) {
    const unsigned char *p = (const unsigned char *)(s ? s : "");
    sbAdd(b, "\"");
    for (; *p; p++) {
        if (*p == '"' || *p == '\\') {
            char esc[3] = {'\\', (char)*p, 0};
            sbAdd(b, esc);
        } else if (*p == '\n') sbAdd(b, "\\n");
        else if (*p == '\t') sbAdd(b, "\\t");
        else if (*p < 32 || *p >= 127) sbAddf(b, "\\x%02x", *p);
        else {
            char c[2] = {(char)*p, 0};
            sbAdd(b, c);
        }
    }
    sbAdd(b, "\"");
}

ANDROIDRT_EXPORT const char *AMediaFormat_toString(AMediaFormat *f) {
    StrBuf b;
    int i;
    if (!f || f->magic != FMT_MAGIC) return NULL;
    memset(&b, 0, sizeof b);
    sbAdd(&b, "AMediaFormat{ ");
    for (i = 0; i < f->count; i++) {
        FmtEntry *e = &f->items[i];
        if (i) sbAdd(&b, ", ");
        sbAdd(&b, e->name);
        sbAdd(&b, "=");
        switch (e->type) {
        case FMT_INT32: sbAddf(&b, "%d", e->i32); break;
        case FMT_INT64: sbAddf(&b, "%lld", (long long)e->i64); break;
        case FMT_FLOAT: sbAddf(&b, "%g", (double)e->f32); break;
        case FMT_DOUBLE: sbAddf(&b, "%.10g", e->f64); break;
        case FMT_SIZE: sbAddf(&b, "%llu", (unsigned long long)e->sz); break;
        case FMT_STRING: sbAddQuoted(&b, e->str); break;
        case FMT_BUFFER: {
            size_t k, lim = e->bufLen < 24 ? e->bufLen : 24;
            sbAdd(&b, "0x");
            for (k = 0; k < lim && e->buf; k++) sbAddf(&b, "%02x", e->buf[k]);
            if (e->bufLen > lim) sbAdd(&b, "...");
            break;
        }
        case FMT_RECT:
            sbAddf(&b, "(%d,%d,%d,%d)", e->rect[0], e->rect[1], e->rect[2], e->rect[3]);
            break;
        default: sbAdd(&b, "?"); break;
        }
    }
    sbAdd(&b, " }");
    if (b.oom || !b.p) {
        free(b.p);
        return NULL;
    }
    free(f->strBuf);
    f->strBuf = b.p;
    return f->strBuf;
}

/* ── AMediaCodecCryptoInfo ─────────────────────────────────────────────── */

#define CRYPTO_MAGIC 0x4D435259u

struct AMediaCodecCryptoInfo {
    uint32_t magic;
    int numSubSamples;
    uint8_t key[16];
    uint8_t iv[16];
    cryptoinfo_mode_t mode;
    size_t *clearBytes;
    size_t *encryptedBytes;
    cryptoinfo_pattern_t pattern;
};

ANDROIDRT_EXPORT AMediaCodecCryptoInfo *AMediaCodecCryptoInfo_new(int numsubsamples, uint8_t key[16],
                                                                  uint8_t iv[16],
                                                                  cryptoinfo_mode_t mode,
                                                                  size_t *clearbytes,
                                                                  size_t *encryptedbytes) {
    AMediaCodecCryptoInfo *ci;
    if (numsubsamples < 0) return NULL;
    ci = (AMediaCodecCryptoInfo *)calloc(1, sizeof *ci);
    if (!ci) return NULL;
    ci->magic = CRYPTO_MAGIC;
    ci->numSubSamples = numsubsamples;
    if (key) memcpy(ci->key, key, 16);
    if (iv) memcpy(ci->iv, iv, 16);
    ci->mode = mode;
    if (numsubsamples > 0) {
        ci->clearBytes = (size_t *)calloc((size_t)numsubsamples, sizeof(size_t));
        ci->encryptedBytes = (size_t *)calloc((size_t)numsubsamples, sizeof(size_t));
        if (!ci->clearBytes || !ci->encryptedBytes) {
            free(ci->clearBytes);
            free(ci->encryptedBytes);
            free(ci);
            return NULL;
        }
        if (clearbytes) memcpy(ci->clearBytes, clearbytes, sizeof(size_t) * (size_t)numsubsamples);
        if (encryptedbytes)
            memcpy(ci->encryptedBytes, encryptedbytes, sizeof(size_t) * (size_t)numsubsamples);
    }
    return ci;
}

ANDROIDRT_EXPORT media_status_t AMediaCodecCryptoInfo_delete(AMediaCodecCryptoInfo *ci) {
    if (!ci) return AMEDIA_OK;
    if (ci->magic != CRYPTO_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    free(ci->clearBytes);
    free(ci->encryptedBytes);
    ci->magic = 0;
    free(ci);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT void AMediaCodecCryptoInfo_setPattern(AMediaCodecCryptoInfo *ci,
                                                       cryptoinfo_pattern_t *pattern) {
    if (!ci || ci->magic != CRYPTO_MAGIC || !pattern) return;
    ci->pattern = *pattern;
}

ANDROIDRT_EXPORT size_t AMediaCodecCryptoInfo_getNumSubSamples(AMediaCodecCryptoInfo *ci) {
    return (ci && ci->magic == CRYPTO_MAGIC) ? (size_t)ci->numSubSamples : 0;
}

ANDROIDRT_EXPORT media_status_t AMediaCodecCryptoInfo_getKey(AMediaCodecCryptoInfo *ci,
                                                             uint8_t *dst) {
    if (!ci || ci->magic != CRYPTO_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!dst) return AMEDIA_ERROR_INVALID_PARAMETER;
    memcpy(dst, ci->key, 16);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodecCryptoInfo_getIV(AMediaCodecCryptoInfo *ci,
                                                            uint8_t *dst) {
    if (!ci || ci->magic != CRYPTO_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!dst) return AMEDIA_ERROR_INVALID_PARAMETER;
    memcpy(dst, ci->iv, 16);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT cryptoinfo_mode_t AMediaCodecCryptoInfo_getMode(AMediaCodecCryptoInfo *ci) {
    return (ci && ci->magic == CRYPTO_MAGIC) ? ci->mode : AMEDIACODECRYPTOINFO_MODE_CLEAR;
}

ANDROIDRT_EXPORT media_status_t AMediaCodecCryptoInfo_getClearBytes(AMediaCodecCryptoInfo *ci,
                                                                    size_t *dst) {
    if (!ci || ci->magic != CRYPTO_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!dst) return AMEDIA_ERROR_INVALID_PARAMETER;
    if (ci->numSubSamples > 0 && ci->clearBytes)
        memcpy(dst, ci->clearBytes, sizeof(size_t) * (size_t)ci->numSubSamples);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodecCryptoInfo_getEncryptedBytes(AMediaCodecCryptoInfo *ci,
                                                                        size_t *dst) {
    if (!ci || ci->magic != CRYPTO_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!dst) return AMEDIA_ERROR_INVALID_PARAMETER;
    if (ci->numSubSamples > 0 && ci->encryptedBytes)
        memcpy(dst, ci->encryptedBytes, sizeof(size_t) * (size_t)ci->numSubSamples);
    return AMEDIA_OK;
}

/* ── AMediaDataSource ──────────────────────────────────────────────────── */

#define DATASRC_MAGIC 0x4D445352u

typedef apak_ssize_t (*AMediaDataSourceReadAtFn)(void *userdata, apak_off64_t offset, void *buffer,
                                                 size_t size);
typedef apak_ssize_t (*AMediaDataSourceGetSizeFn)(void *userdata);
typedef void (*AMediaDataSourceCloseFn)(void *userdata);
typedef apak_ssize_t (*AMediaDataSourceGetAvailableSizeFn)(void *userdata, apak_off64_t offset);

struct AMediaDataSource {
    uint32_t magic;
    void *userdata;
    AMediaDataSourceReadAtFn readAt;
    AMediaDataSourceGetSizeFn getSize;
    AMediaDataSourceCloseFn closeFn;
    AMediaDataSourceGetAvailableSizeFn getAvailableSize;
};

ANDROIDRT_EXPORT AMediaDataSource *AMediaDataSource_new(void) {
    AMediaDataSource *ds = (AMediaDataSource *)calloc(1, sizeof *ds);
    if (ds) ds->magic = DATASRC_MAGIC;
    return ds;
}

ANDROIDRT_EXPORT AMediaDataSource *AMediaDataSource_newUri(const char *uri, int numheaders,
                                                           const char *const *key_values) {
    onceLog(ONCE_DATASOURCE_URI, "AMediaDataSource_newUri is not supported (no network media source)");
    return NULL;
}

ANDROIDRT_EXPORT void AMediaDataSource_delete(AMediaDataSource *ds) {
    if (!ds || ds->magic != DATASRC_MAGIC) return;
    ds->magic = 0;
    free(ds);
}

ANDROIDRT_EXPORT void AMediaDataSource_setUserdata(AMediaDataSource *ds, void *userdata) {
    if (ds && ds->magic == DATASRC_MAGIC) ds->userdata = userdata;
}

ANDROIDRT_EXPORT void AMediaDataSource_setReadAt(AMediaDataSource *ds,
                                                 AMediaDataSourceReadAtFn cb) {
    if (ds && ds->magic == DATASRC_MAGIC) ds->readAt = cb;
}

ANDROIDRT_EXPORT void AMediaDataSource_setGetSize(AMediaDataSource *ds,
                                                  AMediaDataSourceGetSizeFn cb) {
    if (ds && ds->magic == DATASRC_MAGIC) ds->getSize = cb;
}

ANDROIDRT_EXPORT void AMediaDataSource_setClose(AMediaDataSource *ds,
                                                AMediaDataSourceCloseFn cb) {
    if (ds && ds->magic == DATASRC_MAGIC) ds->closeFn = cb;
}

ANDROIDRT_EXPORT void AMediaDataSource_close(AMediaDataSource *ds) {
    if (ds && ds->magic == DATASRC_MAGIC && ds->closeFn) ds->closeFn(ds->userdata);
}

ANDROIDRT_EXPORT void AMediaDataSource_setGetAvailableSize(AMediaDataSource *ds,
                                                           AMediaDataSourceGetAvailableSizeFn cb) {
    if (ds && ds->magic == DATASRC_MAGIC) ds->getAvailableSize = cb;
}

/* ── AMediaExtractor ───────────────────────────────────────────────────── */

#define EXT_MAGIC 0x4D455854u
#define MEDIANDK_MAX_SOURCE (128u * 1024u * 1024u)
#define EXT_WAV_CHUNK 16384u

enum { EX_NONE = 0, EX_WAV = 1, EX_MP3 = 2 };

typedef struct ExSample {
    uint32_t off;
    uint32_t size;
    int64_t timeUs;
} ExSample;

struct AMediaExtractor {
    uint32_t magic;
    int kind;
    uint8_t *data;
    size_t size;
    ExSample *samples;
    size_t nSamples;
    AMediaFormat *trackFormat;
    AMediaFormat *fileFormat;
    int selected;
    long cur;
};

static uint32_t le32(const uint8_t *p) {
    return (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) |
           ((uint32_t)p[3] << 24);
}
static uint32_t le16(const uint8_t *p) { return (uint32_t)p[0] | ((uint32_t)p[1] << 8); }

static void exDropSource(AMediaExtractor *ex) {
    free(ex->data);
    free(ex->samples);
    AMediaFormat_delete(ex->trackFormat);
    AMediaFormat_delete(ex->fileFormat);
    ex->data = NULL;
    ex->size = 0;
    ex->samples = NULL;
    ex->nSamples = 0;
    ex->kind = EX_NONE;
    ex->trackFormat = NULL;
    ex->fileFormat = NULL;
    ex->selected = 0;
    ex->cur = -1;
}

static int exAppendSample(AMediaExtractor *ex, size_t *cap, uint32_t off, uint32_t size,
                          int64_t timeUs) {
    if (ex->nSamples >= *cap) {
        size_t want = *cap ? *cap * 2 : 256;
        ExSample *grown = (ExSample *)realloc(ex->samples, sizeof(ExSample) * want);
        if (!grown) return 0;
        ex->samples = grown;
        *cap = want;
    }
    ex->samples[ex->nSamples].off = off;
    ex->samples[ex->nSamples].size = size;
    ex->samples[ex->nSamples].timeUs = timeUs;
    ex->nSamples++;
    return 1;
}

/* RIFF/WAVE: 8/16/24/32-bit PCM. */
static media_status_t exParseWav(AMediaExtractor *ex) {
    const uint8_t *d = ex->data;
    size_t n = ex->size;
    size_t pos = 12, cap = 0;
    int haveFmt = 0, haveData = 0;
    uint32_t fmtTag = 0, channels = 0, rate = 0, blockAlign = 0, bits = 0;
    size_t dataOff = 0, dataLen = 0;
    uint32_t pcmEncoding;

    if (n < 12 || memcmp(d, "RIFF", 4) != 0 || memcmp(d + 8, "WAVE", 4) != 0) return 0xFF;
    while (pos + 8 <= n) {
        uint32_t sz = le32(d + pos + 4);
        size_t body = pos + 8;
        if (body > n) break;
        if (memcmp(d + pos, "fmt ", 4) == 0 && sz >= 16 && body + 16 <= n) {
            fmtTag = le16(d + body);
            channels = le16(d + body + 2);
            rate = le32(d + body + 4);
            blockAlign = le16(d + body + 12);
            bits = le16(d + body + 14);
            if (fmtTag == 0xFFFE && sz >= 40 && body + 26 <= n) {
                /* WAVE_FORMAT_EXTENSIBLE: the real tag is the first 2 bytes of the subformat GUID */
                fmtTag = le16(d + body + 24);
            }
            haveFmt = 1;
        } else if (memcmp(d + pos, "data", 4) == 0) {
            dataOff = body;
            dataLen = sz;
            if (dataLen == 0 || dataOff + dataLen > n) dataLen = n - dataOff;
            haveData = 1;
        }
        if ((size_t)sz > n - body) break;
        pos = body + sz + (sz & 1);
    }
    if (!haveFmt || !haveData) return 0xFF;
    if (fmtTag != 1 || !channels || !rate || channels > 8 ||
        !(bits == 8 || bits == 16 || bits == 24 || bits == 32)) {
        onceLog(ONCE_WAV_UNSUPPORTED,
                "WAV coding (format %u, %u-bit, %u ch) is not supported; only PCM 8/16/24/32-bit is",
                fmtTag, bits, channels);
        return AMEDIA_ERROR_UNSUPPORTED;
    }
    if (!blockAlign) blockAlign = channels * (bits / 8);
    if (!blockAlign) return 0xFF;
    dataLen = (dataLen / blockAlign) * blockAlign; /* drop a partial trailing frame */
    pcmEncoding = bits == 8 ? 3 : (bits == 16 ? 2 : (bits == 24 ? 21 : 22));

    uint32_t chunk = EXT_WAV_CHUNK - (EXT_WAV_CHUNK % blockAlign);
    if (chunk < blockAlign) chunk = blockAlign;
    for (size_t off = 0; off < dataLen;) {
        size_t sz = dataLen - off;
        int64_t frame = (int64_t)(off / blockAlign);
        int64_t timeUs = frame * 1000000LL / (int64_t)rate;
        if (sz > chunk) sz = chunk;
        if (!exAppendSample(ex, &cap, (uint32_t)(dataOff + off), (uint32_t)sz, timeUs)) {
            ex->nSamples = 0;
            return AMEDIA_ERROR_UNKNOWN;
        }
        off += sz;
    }

    ex->kind = EX_WAV;
    ex->trackFormat = AMediaFormat_new();
    if (!ex->trackFormat) return AMEDIA_ERROR_UNKNOWN;
    AMediaFormat_setString(ex->trackFormat, AMEDIAFORMAT_KEY_MIME, "audio/raw");
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_SAMPLE_RATE, (int32_t)rate);
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_CHANNEL_COUNT, (int32_t)channels);
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_PCM_ENCODING, (int32_t)pcmEncoding);
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_BITS_PER_SAMPLE, (int32_t)bits);
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_MAX_INPUT_SIZE, (int32_t)chunk);
    int64_t durUs = (int64_t)(dataLen / blockAlign) * 1000000LL / (int64_t)rate;
    AMediaFormat_setInt64(ex->trackFormat, AMEDIAFORMAT_KEY_DURATION, durUs);

    ex->fileFormat = AMediaFormat_new();
    if (ex->fileFormat) {
        AMediaFormat_setString(ex->fileFormat, AMEDIAFORMAT_KEY_MIME, "audio/x-wav");
        AMediaFormat_setInt64(ex->fileFormat, AMEDIAFORMAT_KEY_DURATION, durUs);
    }
    return AMEDIA_OK;
}

typedef struct Mp3Hdr {
    int version; /* 1 = MPEG1, 2 = MPEG2, 25 = MPEG2.5 */
    int layer;   /* 1, 2, 3 */
    int rate;
    int channels;
    int samples;
    int frameSize;
    int kbps;
} Mp3Hdr;

static int mp3Header(const uint8_t *p, size_t avail, Mp3Hdr *h) {
    static const int kBr1[3][15] = {
        {0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
        {0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
        {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}};
    static const int kBr2[3][15] = {
        {0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
        {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
        {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}};
    static const int kSr[3][3] = {{11025, 12000, 8000},
                                  {22050, 24000, 16000},
                                  {44100, 48000, 32000}};
    int verBits, layerBits, layer, vIdx, brIdx, srIdx, pad, mode, kbps, rate, frameSize, samples;

    if (avail < 4 || p[0] != 0xFF || (p[1] & 0xE0) != 0xE0) return 0;
    verBits = (p[1] >> 3) & 3;
    if (verBits == 1) return 0;
    layerBits = (p[1] >> 1) & 3;
    if (layerBits == 0) return 0;
    brIdx = (p[2] >> 4) & 15;
    srIdx = (p[2] >> 2) & 3;
    if (brIdx == 0 || brIdx == 15 || srIdx == 3) return 0;
    pad = (p[2] >> 1) & 1;
    mode = (p[3] >> 6) & 3;
    layer = 4 - layerBits;
    vIdx = verBits == 3 ? 2 : (verBits == 2 ? 1 : 0);
    rate = kSr[vIdx][srIdx];
    kbps = (verBits == 3 ? kBr1 : kBr2)[layer - 1][brIdx];
    if (!rate || !kbps) return 0;
    if (layer == 1) {
        frameSize = (12 * kbps * 1000 / rate + pad) * 4;
        samples = 384;
    } else if (layer == 2) {
        frameSize = 144 * kbps * 1000 / rate + pad;
        samples = 1152;
    } else if (verBits == 3) {
        frameSize = 144 * kbps * 1000 / rate + pad;
        samples = 1152;
    } else {
        frameSize = 72 * kbps * 1000 / rate + pad;
        samples = 576;
    }
    if (frameSize < 4 || (size_t)frameSize > avail) return 0;
    if (h) {
        h->version = verBits == 3 ? 1 : (verBits == 2 ? 2 : 25);
        h->layer = layer;
        h->rate = rate;
        h->channels = mode == 3 ? 1 : 2;
        h->samples = samples;
        h->frameSize = frameSize;
        h->kbps = kbps;
    }
    return 1;
}

/* A valid candidate frame must be followed by another valid frame, or reach
 * the end of the file: that rejects a stray 0xFFE in an ID3v1 tag or junk. */
static size_t mp3FindSync(const uint8_t *d, size_t n, size_t from) {
    size_t p = from;
    while (p + 4 <= n) {
        Mp3Hdr h;
        if (mp3Header(d + p, n - p, &h)) {
            if (p + (size_t)h.frameSize + 4 > n ||
                mp3Header(d + p + h.frameSize, n - p - h.frameSize, NULL))
                return p;
        }
        p++;
    }
    return n;
}

static media_status_t exParseMp3(AMediaExtractor *ex) {
    const uint8_t *d = ex->data;
    size_t n = ex->size, pos = 0, cap = 0, p;
    Mp3Hdr first;
    int64_t totalSamples = 0;
    uint32_t maxFrame = 0;

    if (n >= 10 && memcmp(d, "ID3", 3) == 0) {
        uint32_t tagSize = ((uint32_t)(d[6] & 0x7F) << 21) | ((uint32_t)(d[7] & 0x7F) << 14) |
                           ((uint32_t)(d[8] & 0x7F) << 7) | (uint32_t)(d[9] & 0x7F);
        pos = 10 + tagSize;
        if (d[5] & 0x10) pos += 10; /* footer */
        if (pos > n) pos = n;
    }
    p = mp3FindSync(d, n, pos);
    if (p >= n || !mp3Header(d + p, n - p, &first)) return 0xFF;

    while (p + 4 <= n) {
        Mp3Hdr h;
        if (!mp3Header(d + p, n - p, &h) || h.rate != first.rate || h.channels != first.channels ||
            h.samples != first.samples)
            break;
        int64_t timeUs = totalSamples * 1000000LL / (int64_t)first.rate;
        if (!exAppendSample(ex, &cap, (uint32_t)p, (uint32_t)h.frameSize, timeUs)) {
            ex->nSamples = 0;
            return AMEDIA_ERROR_UNKNOWN;
        }
        if ((uint32_t)h.frameSize > maxFrame) maxFrame = (uint32_t)h.frameSize;
        totalSamples += h.samples;
        p += (size_t)h.frameSize;
        /* trailing ID3v1/APE tags or garbage end the stream cleanly */
        if (p + 4 <= n && !mp3Header(d + p, n - p, NULL)) break;
    }
    if (ex->nSamples == 0) return 0xFF;

    ex->kind = EX_MP3;
    int64_t durUs = totalSamples * 1000000LL / (int64_t)first.rate;
    ex->trackFormat = AMediaFormat_new();
    if (!ex->trackFormat) return AMEDIA_ERROR_UNKNOWN;
    AMediaFormat_setString(ex->trackFormat, AMEDIAFORMAT_KEY_MIME, "audio/mpeg");
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_SAMPLE_RATE, first.rate);
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_CHANNEL_COUNT, first.channels);
    AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_MAX_INPUT_SIZE, (int32_t)maxFrame);
    AMediaFormat_setInt64(ex->trackFormat, AMEDIAFORMAT_KEY_DURATION, durUs);
    if (maxFrame > 0) {
        /* average bitrate in bits/s, a hint players show and ExoPlayer-style code reads */
        AMediaFormat_setInt32(ex->trackFormat, AMEDIAFORMAT_KEY_BIT_RATE,
                              (int32_t)((int64_t)ex->size * 8LL * 1000000LL / (durUs ? durUs : 1)));
    }

    ex->fileFormat = AMediaFormat_new();
    if (ex->fileFormat) {
        AMediaFormat_setString(ex->fileFormat, AMEDIAFORMAT_KEY_MIME, "audio/mpeg");
        AMediaFormat_setInt64(ex->fileFormat, AMEDIAFORMAT_KEY_DURATION, durUs);
    }
    return AMEDIA_OK;
}

/* Takes ownership of buf on success and on failure. */
static media_status_t exSetData(AMediaExtractor *ex, uint8_t *buf, size_t len) {
    media_status_t st;
    exDropSource(ex);
    ex->data = buf;
    ex->size = len;
    if (len >= 12 && memcmp(buf, "RIFF", 4) == 0 && memcmp(buf + 8, "WAVE", 4) == 0) {
        st = exParseWav(ex);
    } else {
        st = exParseMp3(ex);
        if (st == 0xFF) {
            if (len >= 4 && memcmp(buf, "OggS", 4) == 0)
                onceLog(ONCE_EXTRACTOR_CONTAINER,
                        "Ogg containers are not supported by the extractor (WAV and MP3 are)");
            else if (len >= 8 && memcmp(buf + 4, "ftyp", 4) == 0)
                onceLog(ONCE_EXTRACTOR_CONTAINER,
                        "MP4/M4A containers are not supported by the extractor (WAV and MP3 are)");
            else if (len >= 4 && buf[0] == 0x1A && buf[1] == 0x45 && buf[2] == 0xDF && buf[3] == 0xA3)
                onceLog(ONCE_EXTRACTOR_CONTAINER,
                        "Matroska/WebM containers are not supported by the extractor (WAV and MP3 are)");
            else
                onceLog(ONCE_EXTRACTOR_CONTAINER,
                        "unrecognised container (the extractor demuxes WAV and MP3)");
        }
    }
    if (st == AMEDIA_ERROR_UNSUPPORTED || st == AMEDIA_ERROR_UNKNOWN) {
        exDropSource(ex);
        return st;
    }
    if (st != AMEDIA_OK) {
        onceLog(ONCE_EXTRACTOR_CONTAINER,
                "container is not a WAV or MP3 stream this extractor can demux");
        exDropSource(ex);
        return AMEDIA_ERROR_UNSUPPORTED;
    }
    return AMEDIA_OK;
}

static media_status_t exReadPath(AMediaExtractor *ex, const char *path) {
    FILE *f;
    long len;
    uint8_t *buf;
    size_t got;

    f = fopen(path, "rb");
    if (!f) {
        onceLog(ONCE_EXTRACTOR_IO, "cannot open media source '%s'", path);
        return AMEDIA_ERROR_IO;
    }
    if (fseek(f, 0, SEEK_END) != 0 || (len = ftell(f)) < 0 || fseek(f, 0, SEEK_SET) != 0) {
        fclose(f);
        onceLog(ONCE_EXTRACTOR_IO, "cannot size media source '%s'", path);
        return AMEDIA_ERROR_IO;
    }
    if ((unsigned long)len > MEDIANDK_MAX_SOURCE) {
        fclose(f);
        onceLog(ONCE_EXTRACTOR_BIG, "media source is larger than %u MiB; the extractor reads the file into memory",
                (unsigned)(MEDIANDK_MAX_SOURCE / (1024 * 1024)));
        return AMEDIA_ERROR_UNSUPPORTED;
    }
    buf = (uint8_t *)malloc((size_t)len ? (size_t)len : 1);
    if (!buf) {
        fclose(f);
        return AMEDIA_ERROR_UNKNOWN;
    }
    got = fread(buf, 1, (size_t)len, f);
    fclose(f);
    if (got != (size_t)len) {
        free(buf);
        onceLog(ONCE_EXTRACTOR_IO, "short read on media source '%s'", path);
        return AMEDIA_ERROR_IO;
    }
    return exSetData(ex, buf, (size_t)len);
}

static media_status_t exReadFd(AMediaExtractor *ex, int fd, apak_off64_t offset,
                               apak_off64_t length) {
#if defined(_WIN32)
    onceLog(ONCE_EXTRACTOR_IO, "setDataSourceFd is not supported on this host");
    return AMEDIA_ERROR_UNSUPPORTED;
#else
    int dfs = dup(fd);
    uint8_t *buf = NULL;
    size_t len = 0, cap = 0;
    media_status_t st;
    if (dfs < 0) {
        onceLog(ONCE_EXTRACTOR_IO, "setDataSourceFd: dup failed");
        return AMEDIA_ERROR_IO;
    }
    if (offset > 0 && lseek(dfs, (off_t)offset, SEEK_SET) < 0) {
        close(dfs);
        onceLog(ONCE_EXTRACTOR_IO, "setDataSourceFd: cannot seek to offset");
        return AMEDIA_ERROR_IO;
    }
    for (;;) {
        ssize_t got;
        size_t want = 65536;
        if (length > 0) {
            apak_off64_t left = length - (apak_off64_t)len;
            if (left <= 0) break;
            if ((apak_off64_t)want > left) want = (size_t)left;
        }
        if (len + want > cap) {
            size_t ncap = cap ? cap * 2 : 131072;
            uint8_t *grown;
            if (len + want > (size_t)MEDIANDK_MAX_SOURCE) {
                free(buf);
                close(dfs);
                onceLog(ONCE_EXTRACTOR_BIG,
                        "media source is larger than %u MiB; the extractor reads the file into memory",
                        (unsigned)(MEDIANDK_MAX_SOURCE / (1024 * 1024)));
                return AMEDIA_ERROR_UNSUPPORTED;
            }
            while (ncap < len + want) ncap *= 2;
            if (ncap > (size_t)MEDIANDK_MAX_SOURCE) ncap = MEDIANDK_MAX_SOURCE;
            grown = (uint8_t *)realloc(buf, ncap);
            if (!grown) {
                free(buf);
                close(dfs);
                return AMEDIA_ERROR_UNKNOWN;
            }
            buf = grown;
            cap = ncap;
        }
        got = read(dfs, buf + len, want);
        if (got < 0) {
            if (errno == EINTR) continue;
            free(buf);
            close(dfs);
            onceLog(ONCE_EXTRACTOR_IO, "setDataSourceFd: read failed");
            return AMEDIA_ERROR_IO;
        }
        if (got == 0) break;
        len += (size_t)got;
    }
    close(dfs);
    if (len == 0) {
        free(buf);
        return AMEDIA_ERROR_IO;
    }
    st = exSetData(ex, buf, len);
    return st;
#endif
}

static media_status_t exReadCustom(AMediaExtractor *ex, AMediaDataSource *ds) {
    apak_ssize_t size;
    uint8_t *buf;
    size_t off = 0;
    media_status_t st;

    if (!ds || ds->magic != DATASRC_MAGIC || !ds->readAt || !ds->getSize) {
        onceLog(ONCE_DATASOURCE_BAD, "setDataSourceCustom needs readAt and getSize callbacks");
        return AMEDIA_ERROR_INVALID_PARAMETER;
    }
    size = ds->getSize(ds->userdata);
    if (size <= 0 || (size_t)size > MEDIANDK_MAX_SOURCE) {
        onceLog(ONCE_DATASOURCE_BAD, "custom data source size is unknown or too large");
        return AMEDIA_ERROR_UNSUPPORTED;
    }
    buf = (uint8_t *)malloc((size_t)size);
    if (!buf) return AMEDIA_ERROR_UNKNOWN;
    while (off < (size_t)size) {
        size_t want = (size_t)size - off;
        apak_ssize_t got;
        if (want > 65536) want = 65536;
        got = ds->readAt(ds->userdata, (apak_off64_t)off, buf + off, want);
        if (got <= 0) {
            free(buf);
            onceLog(ONCE_DATASOURCE_BAD, "custom data source readAt failed at offset %zu", off);
            return AMEDIA_ERROR_IO;
        }
        off += (size_t)got;
    }
    st = exSetData(ex, buf, (size_t)size);
    return st;
}

ANDROIDRT_EXPORT AMediaExtractor *AMediaExtractor_new(void) {
    AMediaExtractor *ex = (AMediaExtractor *)calloc(1, sizeof *ex);
    if (!ex) return NULL;
    ex->magic = EXT_MAGIC;
    ex->cur = -1;
    return ex;
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_delete(AMediaExtractor *ex) {
    if (!ex) return AMEDIA_OK;
    if (ex->magic != EXT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    exDropSource(ex);
    ex->magic = 0;
    free(ex);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_setDataSource(AMediaExtractor *ex,
                                                              const char *location) {
    if (!ex || ex->magic != EXT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!location || !*location) return AMEDIA_ERROR_INVALID_PARAMETER;
    exDropSource(ex);
    if (strncmp(location, "http://", 7) == 0 || strncmp(location, "https://", 8) == 0 ||
        strncmp(location, "rtsp://", 7) == 0) {
        onceLog(ONCE_EXTRACTOR_IO, "network media sources are not supported (setDataSource '%s')",
                location);
        return AMEDIA_ERROR_UNSUPPORTED;
    }
    if (strncmp(location, "file://", 7) == 0) location += 7;
    return exReadPath(ex, location);
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_setDataSourceFd(AMediaExtractor *ex, int fd,
                                                                apak_off64_t offset,
                                                                apak_off64_t length) {
    if (!ex || ex->magic != EXT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (fd < 0) return AMEDIA_ERROR_INVALID_PARAMETER;
    exDropSource(ex);
    return exReadFd(ex, fd, offset, length);
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_setDataSourceCustom(AMediaExtractor *ex,
                                                                    AMediaDataSource *src) {
    if (!ex || ex->magic != EXT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    exDropSource(ex);
    return exReadCustom(ex, src);
}

ANDROIDRT_EXPORT size_t AMediaExtractor_getTrackCount(AMediaExtractor *ex) {
    if (!ex || ex->magic != EXT_MAGIC || ex->kind == EX_NONE) return 0;
    return 1;
}

ANDROIDRT_EXPORT AMediaFormat *AMediaExtractor_getTrackFormat(AMediaExtractor *ex, size_t idx) {
    AMediaFormat *copy;
    if (!ex || ex->magic != EXT_MAGIC || ex->kind == EX_NONE || idx >= 1 || !ex->trackFormat)
        return NULL;
    copy = AMediaFormat_new();
    if (!copy) return NULL;
    if (AMediaFormat_copy(copy, ex->trackFormat) != AMEDIA_OK) {
        AMediaFormat_delete(copy);
        return NULL;
    }
    return copy;
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_selectTrack(AMediaExtractor *ex, size_t idx) {
    if (!ex || ex->magic != EXT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (ex->kind == EX_NONE || idx >= 1) return AMEDIA_ERROR_INVALID_PARAMETER;
    ex->selected = 1;
    ex->cur = ex->nSamples ? 0 : -1;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_unselectTrack(AMediaExtractor *ex, size_t idx) {
    if (!ex || ex->magic != EXT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (ex->kind == EX_NONE || idx >= 1) return AMEDIA_ERROR_INVALID_PARAMETER;
    ex->selected = 0;
    ex->cur = -1;
    return AMEDIA_OK;
}

static int exHaveSample(const AMediaExtractor *ex) {
    return ex->selected && ex->cur >= 0 && (size_t)ex->cur < ex->nSamples;
}

ANDROIDRT_EXPORT apak_ssize_t AMediaExtractor_readSampleData(AMediaExtractor *ex, uint8_t *buffer,
                                                             size_t capacity) {
    ExSample *s;
    if (!ex || ex->magic != EXT_MAGIC || !exHaveSample(ex)) return -1;
    s = &ex->samples[ex->cur];
    if (capacity < s->size || (!buffer && s->size)) {
        onceLog(ONCE_EXTRACTOR_BUFFER_SMALL,
                "sample (%u bytes) does not fit the caller's buffer (%zu bytes)",
                s->size, capacity);
        return -1;
    }
    memcpy(buffer, ex->data + s->off, s->size);
    return (apak_ssize_t)s->size;
}

ANDROIDRT_EXPORT uint32_t AMediaExtractor_getSampleFlags(AMediaExtractor *ex) {
    if (!ex || ex->magic != EXT_MAGIC || !exHaveSample(ex)) return 0;
    return AMEDIAEXTRACTOR_SAMPLE_FLAG_SYNC;
}

ANDROIDRT_EXPORT int AMediaExtractor_getSampleTrackIndex(AMediaExtractor *ex) {
    if (!ex || ex->magic != EXT_MAGIC || !exHaveSample(ex)) return -1;
    return 0;
}

ANDROIDRT_EXPORT int64_t AMediaExtractor_getSampleTime(AMediaExtractor *ex) {
    if (!ex || ex->magic != EXT_MAGIC || !exHaveSample(ex)) return -1;
    return ex->samples[ex->cur].timeUs;
}

ANDROIDRT_EXPORT apak_ssize_t AMediaExtractor_getSampleSize(AMediaExtractor *ex) {
    if (!ex || ex->magic != EXT_MAGIC || !exHaveSample(ex)) return -1;
    return (apak_ssize_t)ex->samples[ex->cur].size;
}

ANDROIDRT_EXPORT bool AMediaExtractor_advance(AMediaExtractor *ex) {
    if (!ex || ex->magic != EXT_MAGIC || !ex->selected || ex->cur < 0) return false;
    ex->cur++;
    if ((size_t)ex->cur >= ex->nSamples) {
        ex->cur = (long)ex->nSamples;
        return false;
    }
    return true;
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_seekTo(AMediaExtractor *ex, int64_t seekPosUs,
                                                       int mode) {
    long best = -1;
    long i;
    if (!ex || ex->magic != EXT_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (ex->kind == EX_NONE || ex->nSamples == 0) return AMEDIA_ERROR_INVALID_OPERATION;
    for (i = 0; i < (long)ex->nSamples; i++) {
        int64_t t = ex->samples[i].timeUs;
        if (mode == AMEDIAEXTRACTOR_SEEK_NEXT_SYNC) {
            if (t >= seekPosUs) {
                best = i;
                break;
            }
        } else if (mode == AMEDIAEXTRACTOR_SEEK_PREVIOUS_SYNC) {
            if (t <= seekPosUs) best = i;
            else break;
        } else { /* CLOSEST_SYNC */
            if (best < 0 ||
                llabs(t - seekPosUs) < llabs(ex->samples[best].timeUs - seekPosUs))
                best = i;
        }
    }
    if (best < 0) {
        onceLog(ONCE_SEEK_END, "seek past the end of the stream answered AMEDIA_ERROR_END_OF_STREAM");
        return AMEDIA_ERROR_END_OF_STREAM;
    }
    ex->cur = best;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT int64_t AMediaExtractor_getCachedDuration(AMediaExtractor *ex) {
    (void)ex;
    return 0; /* the whole source is in memory */
}

ANDROIDRT_EXPORT AMediaFormat *AMediaExtractor_getFileFormat(AMediaExtractor *ex) {
    AMediaFormat *copy;
    if (!ex || ex->magic != EXT_MAGIC || !ex->fileFormat) return NULL;
    copy = AMediaFormat_new();
    if (!copy) return NULL;
    if (AMediaFormat_copy(copy, ex->fileFormat) != AMEDIA_OK) {
        AMediaFormat_delete(copy);
        return NULL;
    }
    return copy;
}

ANDROIDRT_EXPORT media_status_t AMediaExtractor_getSampleFormat(AMediaExtractor *ex,
                                                                 AMediaFormat *fmt) {
    if (!ex || ex->magic != EXT_MAGIC || !fmt) return AMEDIA_ERROR_INVALID_PARAMETER;
    if (!ex->trackFormat) return AMEDIA_ERROR_INVALID_OPERATION;
    return AMediaFormat_copy(fmt, ex->trackFormat);
}

ANDROIDRT_EXPORT PsshInfo *AMediaExtractor_getPsshInfo(AMediaExtractor *ex) {
    (void)ex;
    return NULL;
}

ANDROIDRT_EXPORT AMediaCodecCryptoInfo *AMediaExtractor_getSampleCryptoInfo(AMediaExtractor *ex) {
    (void)ex;
    return NULL;
}

/* ── AMediaCodec ───────────────────────────────────────────────────────── */

#define CODEC_MAGIC 0x4D434F44u
#define CODEC_BUFS 4
#define CODEC_MIN_BUF 4096u
#define CODEC_DEFAULT_BUF 65536u
#define CODEC_MAX_BUF (1024u * 1024u)
#define CODEC_MAX_STREAM (64u * 1024u * 1024u)

enum { CODEC_NONE = 0, CODEC_MPEG = 1, CODEC_RAW = 2 };
enum { CS_CREATED = 0, CS_CONFIGURED = 1, CS_STARTED = 2, CS_STOPPED = 3 };

typedef struct RawChunk {
    uint8_t *data;
    size_t size;
    int64_t timeUs;
    uint32_t flags;
} RawChunk;

struct AMediaCodec {
    uint32_t magic;
    int kind;
    int state;
    char name[64];
    AMediaFormat *inFormat;
    AMediaFormat *outFormat;

    uint8_t *inBuf[CODEC_BUFS];
    size_t inCap[CODEC_BUFS];
    int inOwned[CODEC_BUFS];
    uint8_t *outBuf[CODEC_BUFS];
    size_t outCap[CODEC_BUFS];
    int outOwned[CODEC_BUFS];

    /* audio/mpeg: compressed bytes are collected, decoded when EOS arrives */
    uint8_t *accum;
    size_t accumLen;
    size_t accumCap;
    int eosQueued;
    int decodedDone;
    int decodeFailed;
    int64_t baseTimeUs;
    int haveBaseTime;
    int16_t *pcm;
    size_t pcmBytes;
    size_t pcmPos;
    int64_t pcmDurationUs;
    int formatReported;
    int eosOutputDone;

    /* audio/raw: input chunks pass through in order */
    RawChunk *raw;
    size_t rawCount;
    size_t rawCap;
    size_t rawHead;
};

static void codecClearTransient(AMediaCodec *c) {
    int i;
    free(c->accum);
    c->accum = NULL;
    c->accumLen = 0;
    c->accumCap = 0;
    free(c->pcm);
    c->pcm = NULL;
    c->pcmBytes = 0;
    c->pcmPos = 0;
    c->pcmDurationUs = 0;
    for (i = (int)c->rawHead; i < (int)c->rawCount; i++) free(c->raw[i].data);
    free(c->raw);
    c->raw = NULL;
    c->rawCount = 0;
    c->rawCap = 0;
    c->rawHead = 0;
    c->eosQueued = 0;
    c->decodedDone = 0;
    c->decodeFailed = 0;
    c->haveBaseTime = 0;
    c->baseTimeUs = 0;
    c->formatReported = 0;
    c->eosOutputDone = 0;
    c->inOwned[0] = c->inOwned[1] = c->inOwned[2] = c->inOwned[3] = 0;
    c->outOwned[0] = c->outOwned[1] = c->outOwned[2] = c->outOwned[3] = 0;
}

static void codecFreeBuffers(AMediaCodec *c) {
    int i;
    for (i = 0; i < CODEC_BUFS; i++) {
        free(c->inBuf[i]);
        free(c->outBuf[i]);
        c->inBuf[i] = NULL;
        c->outBuf[i] = NULL;
        c->inCap[i] = 0;
        c->outCap[i] = 0;
    }
}

static size_t codecBufferSize(AMediaCodec *c) {
    int32_t want = 0;
    size_t sz = CODEC_DEFAULT_BUF;
    if (c->inFormat && AMediaFormat_getInt32(c->inFormat, AMEDIAFORMAT_KEY_MAX_INPUT_SIZE, &want) &&
        want > 0) {
        sz = (size_t)want;
        if (sz < CODEC_MIN_BUF) sz = CODEC_MIN_BUF;
        if (sz > CODEC_MAX_BUF) sz = CODEC_MAX_BUF;
    }
    return sz;
}

static int codecAllocBuffers(AMediaCodec *c) {
    int i;
    size_t sz;
    if (c->inBuf[0]) return 1;
    sz = codecBufferSize(c);
    for (i = 0; i < CODEC_BUFS; i++) {
        c->inBuf[i] = (uint8_t *)malloc(sz);
        c->outBuf[i] = (uint8_t *)malloc(sz);
        if (!c->inBuf[i] || !c->outBuf[i]) {
            codecFreeBuffers(c);
            return 0;
        }
        c->inCap[i] = sz;
        c->outCap[i] = sz;
        c->inOwned[i] = 0;
        c->outOwned[i] = 0;
    }
    return 1;
}

static int codecAccumAppend(AMediaCodec *c, const uint8_t *data, size_t size) {
    if (!size) return 1;
    if (size > CODEC_MAX_STREAM || c->accumLen > CODEC_MAX_STREAM - size) {
        onceLog(ONCE_MPEG_TOO_BIG,
                "audio/mpeg stream is larger than %u MiB; the software decoder buffers it whole",
                (unsigned)(CODEC_MAX_STREAM / (1024 * 1024)));
        return 0;
    }
    if (c->accumLen + size > c->accumCap) {
        size_t want = c->accumCap ? c->accumCap * 2 : 131072;
        uint8_t *grown;
        while (want < c->accumLen + size) want *= 2;
        if (want > CODEC_MAX_STREAM) want = CODEC_MAX_STREAM;
        grown = (uint8_t *)realloc(c->accum, want);
        if (!grown) return 0;
        c->accum = grown;
        c->accumCap = want;
    }
    memcpy(c->accum + c->accumLen, data, size);
    c->accumLen += size;
    return 1;
}

static int codecRawPush(AMediaCodec *c, const uint8_t *data, size_t size, int64_t timeUs,
                        uint32_t flags) {
    RawChunk *rc;
    if (c->rawCount >= c->rawCap) {
        size_t want = c->rawCap ? c->rawCap * 2 : 16;
        RawChunk *grown = (RawChunk *)realloc(c->raw, sizeof(RawChunk) * want);
        if (!grown) return 0;
        c->raw = grown;
        c->rawCap = want;
    }
    rc = &c->raw[c->rawCount];
    rc->data = NULL;
    rc->size = size;
    rc->timeUs = timeUs;
    rc->flags = flags;
    if (size) {
        rc->data = (uint8_t *)malloc(size);
        if (!rc->data) return 0;
        memcpy(rc->data, data, size);
    }
    c->rawCount++;
    return 1;
}

static void codecBuildOutFormat(AMediaCodec *c) {
    if (c->outFormat) AMediaFormat_delete(c->outFormat);
    c->outFormat = AMediaFormat_new();
    if (!c->outFormat) return;
    if (c->kind == CODEC_MPEG) {
        AMediaFormat_setString(c->outFormat, AMEDIAFORMAT_KEY_MIME, "audio/raw");
        AMediaFormat_setInt32(c->outFormat, AMEDIAFORMAT_KEY_SAMPLE_RATE, 48000);
        AMediaFormat_setInt32(c->outFormat, AMEDIAFORMAT_KEY_CHANNEL_COUNT, 2);
        AMediaFormat_setInt32(c->outFormat, AMEDIAFORMAT_KEY_PCM_ENCODING, 2);
        AMediaFormat_setInt64(c->outFormat, AMEDIAFORMAT_KEY_DURATION, c->pcmDurationUs);
    } else if (c->inFormat) {
        AMediaFormat_copy(c->outFormat, c->inFormat);
    }
}

static void codecEnsureDecoded(AMediaCodec *c) {
    int16_t *pcm = NULL;
    int frames = 0;
    if (c->decodedDone || !c->eosQueued) return;
    c->decodedDone = 1;
    if (c->accumLen && apak_mp3Decode(c->accum, c->accumLen, &pcm, &frames) && frames > 0) {
        c->pcm = pcm;
        c->pcmBytes = (size_t)frames * 4u; /* 2 channels, 16-bit */
        c->pcmPos = 0;
        c->pcmDurationUs = (int64_t)frames * 1000000LL / 48000LL;
    } else {
        free(pcm);
        c->decodeFailed = 1;
        c->pcmDurationUs = 0;
        onceLog(ONCE_MPEG_BAD_STREAM, "audio/mpeg stream had no MP3 frames the software decoder could read");
    }
    codecBuildOutFormat(c);
}

static int codecFindFreeOut(AMediaCodec *c) {
    int i;
    for (i = 0; i < CODEC_BUFS; i++) {
        if (!c->outOwned[i]) return i;
    }
    return -1;
}

static AMediaCodec *codecNew(int kind, const char *name) {
    AMediaCodec *c = (AMediaCodec *)calloc(1, sizeof *c);
    if (!c) return NULL;
    c->magic = CODEC_MAGIC;
    c->kind = kind;
    c->state = CS_CREATED;
    snprintf(c->name, sizeof c->name, "%s", name ? name : "androidrt.software.decoder");
    return c;
}

ANDROIDRT_EXPORT AMediaCodec *AMediaCodec_createCodecByName(const char *name) {
    if (name) {
        if (strstr(name, "mp3") || strstr(name, "mpeg") || strstr(name, "MP3") ||
            strstr(name, "MPEG"))
            return codecNew(CODEC_MPEG, name);
        if (strstr(name, "raw"))
            return codecNew(CODEC_RAW, name);
    }
    onceLog(ONCE_DECODER_MISSING, "no codec named '%s' (software codecs: audio/mpeg, audio/raw)",
            name ? name : "(null)");
    return NULL;
}

ANDROIDRT_EXPORT AMediaCodec *AMediaCodec_createDecoderByType(const char *mime_type) {
    if (!mime_type) return NULL;
    if (strcmp(mime_type, "audio/mpeg") == 0) return codecNew(CODEC_MPEG, "androidrt.audio.mpeg.decoder");
    if (strcmp(mime_type, "audio/raw") == 0) return codecNew(CODEC_RAW, "androidrt.audio.raw.decoder");
    onceLog(ONCE_DECODER_MISSING,
            "no decoder for mime '%s' (software codecs: audio/mpeg, audio/raw; no hardware codec on this device)",
            mime_type);
    return NULL;
}

ANDROIDRT_EXPORT AMediaCodec *AMediaCodec_createEncoderByType(const char *mime_type) {
    onceLog(ONCE_ENCODER_MISSING,
            "no encoder for mime '%s' (MediaCodec encoding is not implemented; no hardware encoder)",
            mime_type ? mime_type : "(null)");
    return NULL;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_delete(AMediaCodec *c) {
    if (!c) return AMEDIA_OK;
    if (c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    codecClearTransient(c);
    codecFreeBuffers(c);
    AMediaFormat_delete(c->inFormat);
    AMediaFormat_delete(c->outFormat);
    c->magic = 0;
    free(c);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_configure(AMediaCodec *c, const AMediaFormat *format,
                                                      ANativeWindow *surface, AMediaCrypto *crypto,
                                                      uint32_t flags) {
    const char *mime = NULL;
    int kind;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!format || format->magic != FMT_MAGIC) return AMEDIA_ERROR_INVALID_PARAMETER;
    if (c->state != CS_CREATED && c->state != CS_STOPPED) return AMEDIA_ERROR_INVALID_OPERATION;
    if (!AMediaFormat_getString((AMediaFormat *)format, AMEDIAFORMAT_KEY_MIME, &mime) || !mime)
        return AMEDIA_ERROR_INVALID_PARAMETER;
    if (flags & AMEDIACODEC_CONFIGURE_FLAG_ENCODE) {
        onceLog(ONCE_ENCODER_MISSING,
                "no encoder for mime '%s' (MediaCodec encoding is not implemented; no hardware encoder)",
                mime);
        return AMEDIA_ERROR_UNSUPPORTED;
    }
    if (strcmp(mime, "audio/mpeg") == 0) kind = CODEC_MPEG;
    else if (strcmp(mime, "audio/raw") == 0) kind = CODEC_RAW;
    else {
        onceLog(ONCE_DECODER_MISSING, "configure: mime '%s' has no software codec", mime);
        return AMEDIA_ERROR_UNSUPPORTED;
    }
    if (surface && kind == CODEC_MPEG) {
        /* audio decoders ignore a surface on Android; accept it as a no-op */
    }
    (void)crypto;
    codecClearTransient(c);
    codecFreeBuffers(c);
    AMediaFormat_delete(c->inFormat);
    c->inFormat = AMediaFormat_new();
    if (!c->inFormat) return AMEDIA_ERROR_UNKNOWN;
    if (AMediaFormat_copy(c->inFormat, (AMediaFormat *)format) != AMEDIA_OK)
        return AMEDIA_ERROR_UNKNOWN;
    AMediaFormat_delete(c->outFormat);
    c->outFormat = NULL;
    c->kind = kind;
    c->state = CS_CONFIGURED;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_start(AMediaCodec *c) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (c->state == CS_STARTED) return AMEDIA_ERROR_INVALID_OPERATION;
    if (c->state != CS_CONFIGURED && c->state != CS_STOPPED)
        return AMEDIA_ERROR_INVALID_OPERATION;
    codecClearTransient(c);
    if (!codecAllocBuffers(c)) return AMEDIACODEC_ERROR_INSUFFICIENT_RESOURCE;
    c->state = CS_STARTED;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_stop(AMediaCodec *c) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (c->state != CS_STARTED) return AMEDIA_ERROR_INVALID_OPERATION;
    codecClearTransient(c);
    c->state = CS_STOPPED;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_flush(AMediaCodec *c) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (c->state != CS_STARTED) return AMEDIA_ERROR_INVALID_OPERATION;
    codecClearTransient(c);
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT uint8_t *AMediaCodec_getInputBuffer(AMediaCodec *c, size_t idx, size_t *out_size) {
    if (!c || c->magic != CODEC_MAGIC || idx >= CODEC_BUFS || !c->inBuf[idx]) return NULL;
    if (out_size) *out_size = c->inCap[idx];
    return c->inBuf[idx];
}

ANDROIDRT_EXPORT uint8_t *AMediaCodec_getOutputBuffer(AMediaCodec *c, size_t idx,
                                                      size_t *out_size) {
    if (!c || c->magic != CODEC_MAGIC || idx >= CODEC_BUFS || !c->outBuf[idx]) return NULL;
    if (out_size) *out_size = c->outCap[idx];
    return c->outBuf[idx];
}

ANDROIDRT_EXPORT apak_ssize_t AMediaCodec_dequeueInputBuffer(AMediaCodec *c, int64_t timeoutUs) {
    int i;
    (void)timeoutUs;
    if (!c || c->magic != CODEC_MAGIC || c->state != CS_STARTED) return -1;
    for (i = 0; i < CODEC_BUFS; i++) {
        if (!c->inOwned[i]) {
            c->inOwned[i] = 1;
            return i;
        }
    }
    return AMEDIACODEC_INFO_TRY_AGAIN_LATER;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_queueInputBuffer(AMediaCodec *c, size_t idx,
                                                             int64_t offset, size_t size,
                                                             uint64_t time, uint32_t flags) {
    const uint8_t *src;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (c->state != CS_STARTED) return AMEDIA_ERROR_INVALID_OPERATION;
    if (idx >= CODEC_BUFS || offset < 0 || !c->inBuf[idx]) return AMEDIA_ERROR_INVALID_PARAMETER;
    if ((uint64_t)offset > c->inCap[idx] || size > c->inCap[idx] - (size_t)offset)
        return AMEDIA_ERROR_INVALID_PARAMETER;
    src = c->inBuf[idx] + (size_t)offset;
    c->inOwned[idx] = 0;

    if (c->kind == CODEC_MPEG) {
        if (size > 0 && !c->haveBaseTime) {
            c->baseTimeUs = (int64_t)time;
            c->haveBaseTime = 1;
        }
        if (size > 0 && !codecAccumAppend(c, src, size)) return AMEDIA_ERROR_UNKNOWN;
        if (flags & AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM) c->eosQueued = 1;
        return AMEDIA_OK;
    }
    /* CODEC_RAW */
    if (!codecRawPush(c, src, size, (int64_t)time, flags)) return AMEDIA_ERROR_UNKNOWN;
    if (flags & AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM) c->eosQueued = 1;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_queueSecureInputBuffer(AMediaCodec *c, size_t idx,
                                                                   int64_t offset,
                                                                   AMediaCodecCryptoInfo *ci,
                                                                   uint64_t time, uint32_t flags) {
    (void)idx;
    (void)offset;
    (void)ci;
    (void)time;
    (void)flags;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    onceLog(ONCE_SECURE_UNSUPPORTED, "encrypted input buffers are not supported");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT apak_ssize_t AMediaCodec_dequeueOutputBuffer(AMediaCodec *c,
                                                              AMediaCodecBufferInfo *info,
                                                              int64_t timeoutUs) {
    (void)timeoutUs;
    if (!c || c->magic != CODEC_MAGIC || !info || c->state != CS_STARTED)
        return AMEDIACODEC_INFO_TRY_AGAIN_LATER;

    if (c->kind == CODEC_MPEG) {
        int oi;
        codecEnsureDecoded(c);
        if (!c->eosQueued) return AMEDIACODEC_INFO_TRY_AGAIN_LATER;
        if (!c->formatReported) {
            c->formatReported = 1;
            if (!c->outFormat) codecBuildOutFormat(c);
            return AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED;
        }
        if (c->pcm && c->pcmPos < c->pcmBytes) {
            size_t chunk, left = c->pcmBytes - c->pcmPos;
            oi = codecFindFreeOut(c);
            if (oi < 0) return AMEDIACODEC_INFO_TRY_AGAIN_LATER;
            chunk = c->outCap[oi] < left ? c->outCap[oi] : left;
            if (chunk < left && chunk > 4) chunk -= chunk % 4; /* whole stereo frames */
            memcpy(c->outBuf[oi], (const uint8_t *)c->pcm + c->pcmPos, chunk);
            c->outOwned[oi] = 1;
            memset(info, 0, sizeof *info);
            info->offset = 0;
            info->size = (int32_t)chunk;
            info->presentationTimeUs =
                c->baseTimeUs + (int64_t)(c->pcmPos / 4u) * 1000000LL / 48000LL;
            info->flags = 0;
            c->pcmPos += chunk;
            return oi;
        }
        if (!c->eosOutputDone) {
            oi = codecFindFreeOut(c);
            if (oi < 0) return AMEDIACODEC_INFO_TRY_AGAIN_LATER;
            c->outOwned[oi] = 1;
            memset(info, 0, sizeof *info);
            info->offset = 0;
            info->size = 0;
            info->presentationTimeUs = c->baseTimeUs + c->pcmDurationUs;
            info->flags = AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM;
            c->eosOutputDone = 1;
            return oi;
        }
        return AMEDIACODEC_INFO_TRY_AGAIN_LATER;
    }

    /* CODEC_RAW */
    if (c->rawHead >= c->rawCount) return AMEDIACODEC_INFO_TRY_AGAIN_LATER;
    if (!c->formatReported) {
        c->formatReported = 1;
        if (!c->outFormat) codecBuildOutFormat(c);
        return AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED;
    }
    {
        RawChunk *rc = &c->raw[c->rawHead];
        int oi = codecFindFreeOut(c);
        if (oi < 0) return AMEDIACODEC_INFO_TRY_AGAIN_LATER;
        if (rc->size > c->outCap[oi]) return AMEDIA_ERROR_INVALID_PARAMETER;
        if (rc->size) memcpy(c->outBuf[oi], rc->data, rc->size);
        c->outOwned[oi] = 1;
        memset(info, 0, sizeof *info);
        info->offset = 0;
        info->size = (int32_t)rc->size;
        info->presentationTimeUs = rc->timeUs;
        info->flags = rc->flags;
        free(rc->data);
        rc->data = NULL;
        c->rawHead++;
        if (c->rawHead == c->rawCount) {
            c->rawHead = c->rawCount = 0; /* queue drained; keep the array */
        }
        return oi;
    }
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_releaseOutputBuffer(AMediaCodec *c, size_t idx,
                                                               bool render) {
    (void)render;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (idx >= CODEC_BUFS) return AMEDIA_ERROR_INVALID_PARAMETER;
    c->outOwned[idx] = 0;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_releaseOutputBufferAtTime(AMediaCodec *c, size_t idx,
                                                                      int64_t timestampNs) {
    (void)timestampNs;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (idx >= CODEC_BUFS) return AMEDIA_ERROR_INVALID_PARAMETER;
    c->outOwned[idx] = 0;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_setOutputSurface(AMediaCodec *c, ANativeWindow *surface) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!surface) return AMEDIA_OK;
    onceLog(ONCE_SURFACE_UNSUPPORTED,
            "video output surfaces are not supported (no video codec in this runtime)");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_setParameters(AMediaCodec *c, const AMediaFormat *params) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!params || params->magic != FMT_MAGIC) return AMEDIA_ERROR_INVALID_PARAMETER;
    return AMEDIA_OK; /* hints such as operating-rate do not change the software decoder */
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_signalEndOfInputStream(AMediaCodec *c) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    onceLog(ONCE_SIGNAL_EOS, "signalEndOfInputStream is for encoders; no encoder is supported");
    return AMEDIA_ERROR_INVALID_OPERATION;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_createInputSurface(AMediaCodec *c,
                                                               ANativeWindow **surface) {
    if (surface) *surface = NULL;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    onceLog(ONCE_ENCODER_SURFACE, "input surfaces need an encoder; no encoder is supported");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_createPersistentInputSurface(ANativeWindow **surface) {
    if (surface) *surface = NULL;
    onceLog(ONCE_ENCODER_SURFACE, "input surfaces need an encoder; no encoder is supported");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_setInputSurface(AMediaCodec *c, ANativeWindow *surface) {
    (void)surface;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    onceLog(ONCE_ENCODER_SURFACE, "input surfaces need an encoder; no encoder is supported");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT AMediaFormat *AMediaCodec_getOutputFormat(AMediaCodec *c) {
    AMediaFormat *copy;
    AMediaFormat *src;
    if (!c || c->magic != CODEC_MAGIC) return NULL;
    src = c->outFormat ? c->outFormat : c->inFormat;
    if (!src) return NULL;
    copy = AMediaFormat_new();
    if (!copy) return NULL;
    if (AMediaFormat_copy(copy, src) != AMEDIA_OK) {
        AMediaFormat_delete(copy);
        return NULL;
    }
    return copy;
}

ANDROIDRT_EXPORT AMediaFormat *AMediaCodec_getInputFormat(AMediaCodec *c) {
    AMediaFormat *copy;
    if (!c || c->magic != CODEC_MAGIC || !c->inFormat) return NULL;
    copy = AMediaFormat_new();
    if (!copy) return NULL;
    if (AMediaFormat_copy(copy, c->inFormat) != AMEDIA_OK) {
        AMediaFormat_delete(copy);
        return NULL;
    }
    return copy;
}

ANDROIDRT_EXPORT AMediaFormat *AMediaCodec_getBufferFormat(AMediaCodec *c, size_t idx) {
    if (!c || c->magic != CODEC_MAGIC || idx >= CODEC_BUFS) return NULL;
    return c->outFormat ? AMediaCodec_getOutputFormat(c) : AMediaCodec_getInputFormat(c);
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_getName(AMediaCodec *c, char **out_name) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    if (!out_name) return AMEDIA_ERROR_INVALID_PARAMETER;
    *out_name = dupStr(c->name);
    return *out_name ? AMEDIA_OK : AMEDIA_ERROR_UNKNOWN;
}

ANDROIDRT_EXPORT void AMediaCodec_releaseName(AMediaCodec *c, char *name) {
    (void)c;
    free(name);
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_setAsyncNotifyCallback(
    AMediaCodec *c, AMediaCodecOnAsyncNotifyCallback callback, void *userdata) {
    (void)callback;
    (void)userdata;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    onceLog(ONCE_ASYNC_UNSUPPORTED,
            "async mode (AMediaCodec_setAsyncNotifyCallback) is not implemented; use the synchronous dequeue API");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_setOnFrameRenderedCallback(
    AMediaCodec *c, AMediaCodecOnFrameRendered callback, void *userdata) {
    (void)callback;
    (void)userdata;
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT media_status_t AMediaCodec_releaseCrypto(AMediaCodec *c) {
    if (!c || c->magic != CODEC_MAGIC) return AMEDIA_ERROR_INVALID_OBJECT;
    return AMEDIA_OK;
}

ANDROIDRT_EXPORT bool AMediaCodecActionCode_isRecoverable(int32_t actionCode) {
    return actionCode == 1; /* ACTION_CODE_RECOVERABLE */
}

ANDROIDRT_EXPORT bool AMediaCodecActionCode_isTransient(int32_t actionCode) {
    return actionCode == 2; /* ACTION_CODE_TRANSIENT */
}

/* ── AMediaMuxer ───────────────────────────────────────────────────────── */

ANDROIDRT_EXPORT AMediaMuxer *AMediaMuxer_new(int fd, int format) {
    (void)fd;
    (void)format;
    onceLog(ONCE_MUXER,
            "AMediaMuxer is not supported (no MP4/WebM/3GPP muxer in this runtime)");
    return NULL;
}

ANDROIDRT_EXPORT AMediaMuxer *AMediaMuxer_append(int fd, int mode) {
    (void)fd;
    (void)mode;
    onceLog(ONCE_MUXER,
            "AMediaMuxer is not supported (no MP4/WebM/3GPP muxer in this runtime)");
    return NULL;
}

ANDROIDRT_EXPORT media_status_t AMediaMuxer_delete(AMediaMuxer *m) {
    return m ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaMuxer_setLocation(AMediaMuxer *m, float latitude,
                                                        float longitude) {
    (void)latitude;
    (void)longitude;
    return m ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaMuxer_setOrientationHint(AMediaMuxer *m, int degrees) {
    (void)degrees;
    return m ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT apak_ssize_t AMediaMuxer_addTrack(AMediaMuxer *m, const AMediaFormat *format) {
    (void)m;
    (void)format;
    return -1;
}

ANDROIDRT_EXPORT media_status_t AMediaMuxer_start(AMediaMuxer *m) {
    return m ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaMuxer_stop(AMediaMuxer *m) {
    return m ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaMuxer_writeSampleData(AMediaMuxer *m, size_t trackIdx,
                                                            const uint8_t *data,
                                                            const AMediaCodecBufferInfo *info) {
    (void)trackIdx;
    (void)data;
    (void)info;
    return m ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT apak_ssize_t AMediaMuxer_getTrackCount(AMediaMuxer *m) {
    return m ? 0 : -1;
}

ANDROIDRT_EXPORT AMediaFormat *AMediaMuxer_getTrackFormat(AMediaMuxer *m, size_t idx) {
    (void)m;
    (void)idx;
    return NULL;
}

/* ── AMediaCrypto / AMediaDrm ──────────────────────────────────────────── */

ANDROIDRT_EXPORT bool AMediaCrypto_isCryptoSchemeSupported(const AMediaUUID uuid) {
    (void)uuid;
    return false;
}

ANDROIDRT_EXPORT bool AMediaCrypto_requiresSecureDecoderComponent(const char *mime) {
    (void)mime;
    return false;
}

ANDROIDRT_EXPORT AMediaCrypto *AMediaCrypto_new(const AMediaUUID uuid, const void *initData,
                                                size_t initDataSize) {
    (void)uuid;
    (void)initData;
    (void)initDataSize;
    onceLog(ONCE_CRYPTO, "AMediaCrypto is not supported (no ClearKey/Widevine crypto module)");
    return NULL;
}

ANDROIDRT_EXPORT void AMediaCrypto_delete(AMediaCrypto *crypto) { (void)crypto; }

ANDROIDRT_EXPORT bool AMediaDrm_isCryptoSchemeSupported(const uint8_t *uuid, const char *mimeType) {
    (void)uuid;
    (void)mimeType;
    return false;
}

ANDROIDRT_EXPORT AMediaDrm *AMediaDrm_createByUUID(const uint8_t *uuid) {
    (void)uuid;
    onceLog(ONCE_DRM,
            "AMediaDrm is not supported (no Widevine/DRM plugin or device provisioning on this runtime)");
    return NULL;
}

ANDROIDRT_EXPORT void AMediaDrm_release(AMediaDrm *drm) { (void)drm; }

ANDROIDRT_EXPORT media_status_t AMediaDrm_setOnEventListener(AMediaDrm *drm,
                                                             AMediaDrmEventListener listener) {
    (void)listener;
    return drm ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_setOnExpirationUpdateListener(
    AMediaDrm *drm, AMediaDrmExpirationUpdateListener listener) {
    (void)listener;
    return drm ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_setOnKeysChangeListener(
    AMediaDrm *drm, AMediaDrmKeysChangeListener listener) {
    (void)listener;
    return drm ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_openSession(AMediaDrm *drm,
                                                      AMediaDrmSessionId *sessionId) {
    (void)sessionId;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_closeSession(AMediaDrm *drm,
                                                       const AMediaDrmSessionId *sessionId) {
    (void)sessionId;
    return drm ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_getKeyRequest(
    AMediaDrm *drm, const AMediaDrmScope *scope, const uint8_t *init, size_t initSize,
    const char *mimeType, AMediaDrmKeyType keyType, const AMediaDrmKeyValue *optionalParameters,
    size_t numOptionalParameters, const uint8_t **keyRequest, size_t *keyRequestSize) {
    (void)scope;
    (void)init;
    (void)initSize;
    (void)mimeType;
    (void)keyType;
    (void)optionalParameters;
    (void)numOptionalParameters;
    (void)keyRequest;
    (void)keyRequestSize;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_getKeyRequestWithDefaultUrlAndType(
    AMediaDrm *drm, const AMediaDrmScope *scope, const uint8_t *init, size_t initSize,
    const char *mimeType, AMediaDrmKeyType keyType, const AMediaDrmKeyValue *optionalParameters,
    size_t numOptionalParameters, const uint8_t **keyRequest, size_t *keyRequestSize,
    const char **defaultUrl, AMediaDrmKeyRequestType *keyRequestType) {
    (void)scope;
    (void)init;
    (void)initSize;
    (void)mimeType;
    (void)keyType;
    (void)optionalParameters;
    (void)numOptionalParameters;
    (void)keyRequest;
    (void)keyRequestSize;
    (void)defaultUrl;
    (void)keyRequestType;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_provideKeyResponse(AMediaDrm *drm,
                                                             const AMediaDrmScope *scope,
                                                             const uint8_t *response,
                                                             size_t responseSize,
                                                             AMediaDrmKeySetId *keySetId) {
    (void)scope;
    (void)response;
    (void)responseSize;
    (void)keySetId;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_restoreKeys(AMediaDrm *drm,
                                                      const AMediaDrmSessionId *sessionId,
                                                      const AMediaDrmKeySetId *keySetId) {
    (void)sessionId;
    (void)keySetId;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_removeKeys(AMediaDrm *drm,
                                                     const AMediaDrmSessionId *keySetId) {
    (void)keySetId;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_queryKeyStatus(AMediaDrm *drm,
                                                         const AMediaDrmSessionId *sessionId,
                                                         AMediaDrmKeyValue *keyValuePairs,
                                                         size_t *numPairs) {
    (void)sessionId;
    (void)keyValuePairs;
    (void)numPairs;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_getProvisionRequest(AMediaDrm *drm,
                                                              const uint8_t **provisionRequest,
                                                              size_t *provisionRequestSize,
                                                              const char **serverUrl) {
    (void)provisionRequest;
    (void)provisionRequestSize;
    (void)serverUrl;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_provideProvisionResponse(AMediaDrm *drm,
                                                                   const uint8_t *response,
                                                                   size_t responseSize) {
    (void)response;
    (void)responseSize;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_getSecureStops(AMediaDrm *drm,
                                                         AMediaDrmSecureStop *secureStops,
                                                         size_t *numSecureStops) {
    (void)secureStops;
    (void)numSecureStops;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_releaseSecureStops(
    AMediaDrm *drm, const AMediaDrmSecureStop *ssRelease) {
    (void)ssRelease;
    return drm ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_getPropertyString(AMediaDrm *drm,
                                                            const char *propertyName,
                                                            const char **propertyValue) {
    (void)propertyName;
    (void)propertyValue;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_getPropertyByteArray(AMediaDrm *drm,
                                                               const char *propertyName,
                                                               AMediaDrmByteArray *propertyValue) {
    (void)propertyName;
    (void)propertyValue;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_setPropertyString(AMediaDrm *drm,
                                                            const char *propertyName,
                                                            const char *value) {
    (void)propertyName;
    (void)value;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_setPropertyByteArray(AMediaDrm *drm,
                                                               const char *propertyName,
                                                               const uint8_t *value,
                                                               size_t valueSize) {
    (void)propertyName;
    (void)value;
    (void)valueSize;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_encrypt(AMediaDrm *drm,
                                                  const AMediaDrmSessionId *sessionId,
                                                  const char *cipherAlgorithm, uint8_t *keyId,
                                                  uint8_t *iv, const uint8_t *input,
                                                  uint8_t *output, size_t dataSize) {
    (void)sessionId;
    (void)cipherAlgorithm;
    (void)keyId;
    (void)iv;
    (void)input;
    (void)output;
    (void)dataSize;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_decrypt(AMediaDrm *drm,
                                                  const AMediaDrmSessionId *sessionId,
                                                  const char *cipherAlgorithm, uint8_t *keyId,
                                                  uint8_t *iv, const uint8_t *input,
                                                  uint8_t *output, size_t dataSize) {
    (void)sessionId;
    (void)cipherAlgorithm;
    (void)keyId;
    (void)iv;
    (void)input;
    (void)output;
    (void)dataSize;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_sign(AMediaDrm *drm,
                                               const AMediaDrmSessionId *sessionId,
                                               const char *macAlgorithm, uint8_t *keyId,
                                               uint8_t *message, size_t messageSize,
                                               uint8_t *signature, size_t *signatureSize) {
    (void)sessionId;
    (void)macAlgorithm;
    (void)keyId;
    (void)message;
    (void)messageSize;
    (void)signature;
    (void)signatureSize;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AMediaDrm_verify(AMediaDrm *drm,
                                                 const AMediaDrmSessionId *sessionId,
                                                 const char *macAlgorithm, uint8_t *keyId,
                                                 const uint8_t *message, size_t messageSize,
                                                 const uint8_t *signature, size_t signatureSize) {
    (void)sessionId;
    (void)macAlgorithm;
    (void)keyId;
    (void)message;
    (void)messageSize;
    (void)signature;
    (void)signatureSize;
    return drm ? AMEDIA_ERROR_UNSUPPORTED : AMEDIA_ERROR_INVALID_OBJECT;
}

/* ── AImageReader / AImage ─────────────────────────────────────────────── */

ANDROIDRT_EXPORT media_status_t AImageReader_new(int32_t width, int32_t height, int32_t format,
                                                 int32_t maxImages, AImageReader **reader) {
    (void)width;
    (void)height;
    (void)format;
    (void)maxImages;
    if (reader) *reader = NULL;
    onceLog(ONCE_IMAGEREADER,
            "AImageReader is not available (no camera or GPU image producer on this runtime)");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT media_status_t AImageReader_newWithUsage(int32_t width, int32_t height,
                                                          int32_t format, uint64_t usage,
                                                          int32_t maxImages,
                                                          AImageReader **reader) {
    (void)width;
    (void)height;
    (void)format;
    (void)usage;
    (void)maxImages;
    if (reader) *reader = NULL;
    onceLog(ONCE_IMAGEREADER,
            "AImageReader is not available (no camera or GPU image producer on this runtime)");
    return AMEDIA_ERROR_UNSUPPORTED;
}

ANDROIDRT_EXPORT void AImageReader_delete(AImageReader *reader) { (void)reader; }

ANDROIDRT_EXPORT media_status_t AImageReader_getWindow(AImageReader *reader,
                                                       ANativeWindow **window) {
    (void)reader;
    if (window) *window = NULL;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_getWidth(const AImageReader *reader, int32_t *width) {
    (void)reader;
    (void)width;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_getHeight(const AImageReader *reader,
                                                       int32_t *height) {
    (void)reader;
    (void)height;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_getFormat(const AImageReader *reader,
                                                       int32_t *format) {
    (void)reader;
    (void)format;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_getMaxImages(const AImageReader *reader,
                                                          int32_t *maxImages) {
    (void)reader;
    (void)maxImages;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_acquireNextImage(AImageReader *reader,
                                                              AImage **image) {
    (void)reader;
    if (image) *image = NULL;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_acquireLatestImage(AImageReader *reader,
                                                                AImage **image) {
    (void)reader;
    if (image) *image = NULL;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_acquireNextImageAsync(AImageReader *reader,
                                                                   AImage **image,
                                                                   int *acquireFenceFd) {
    (void)reader;
    if (image) *image = NULL;
    if (acquireFenceFd) *acquireFenceFd = -1;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_acquireLatestImageAsync(AImageReader *reader,
                                                                     AImage **image,
                                                                     int *acquireFenceFd) {
    (void)reader;
    if (image) *image = NULL;
    if (acquireFenceFd) *acquireFenceFd = -1;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_setImageListener(AImageReader *reader,
                                                              AImageReader_ImageListener *listener) {
    (void)listener;
    return reader ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImageReader_setBufferRemovedListener(
    AImageReader *reader, AImageReader_BufferRemovedListener *listener) {
    (void)listener;
    return reader ? AMEDIA_OK : AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT void AImage_delete(AImage *image) { (void)image; }

ANDROIDRT_EXPORT void AImage_deleteAsync(AImage *image, int releaseFenceFd) {
    (void)image;
    (void)releaseFenceFd;
}

ANDROIDRT_EXPORT media_status_t AImage_getWidth(const AImage *image, int32_t *width) {
    (void)image;
    (void)width;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getHeight(const AImage *image, int32_t *height) {
    (void)image;
    (void)height;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getFormat(const AImage *image, int32_t *format) {
    (void)image;
    (void)format;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getCropRect(const AImage *image, AImageCropRect *rect) {
    (void)image;
    (void)rect;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getTimestamp(const AImage *image, int64_t *timestampNs) {
    (void)image;
    (void)timestampNs;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getNumberOfPlanes(const AImage *image, int32_t *numPlanes) {
    (void)image;
    (void)numPlanes;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getPlanePixelStride(const AImage *image, int planeIdx,
                                                           int32_t *pixelStride) {
    (void)image;
    (void)planeIdx;
    (void)pixelStride;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getPlaneRowStride(const AImage *image, int planeIdx,
                                                         int32_t *rowStride) {
    (void)image;
    (void)planeIdx;
    (void)rowStride;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getPlaneData(const AImage *image, int planeIdx,
                                                    uint8_t **data, int *dataLength) {
    (void)image;
    (void)planeIdx;
    if (data) *data = NULL;
    if (dataLength) *dataLength = 0;
    return AMEDIA_ERROR_INVALID_OBJECT;
}

ANDROIDRT_EXPORT media_status_t AImage_getHardwareBuffer(const AImage *image,
                                                         AHardwareBuffer **buffer) {
    (void)image;
    if (buffer) *buffer = NULL;
    return AMEDIA_ERROR_INVALID_OBJECT;
}
