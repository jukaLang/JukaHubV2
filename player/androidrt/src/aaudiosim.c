/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* aaudiosim.c — libaaudio.so: AAudio (API 26+) for NDK apps on the A133P.
 *
 * AAudio is the API every modern native audio stack asks for first: SDL2 from
 * 2.0.22 picks its AAudio driver when the library is present, oboe and cpal
 * open an AAudio stream before falling back to OpenSL ES, and miniaudio (the
 * Glory of Rome title) probes AAudio for every device it opens. Without this
 * library a title that names libaaudio.so in DT_NEEDED does not even load, and
 * a title that probes it silently loses the path its author tuned for.
 *
 * The shim covers what an output stream needs:
 *
 *   AAudio_createStreamBuilder → setters → openStream →
 *   requestStart → data callback (or Stream_write) → requestStop → close
 *
 * PCM lands where every other path in this runtime puts it: the mixer's
 * pushed-PCM feed (src/wavmix.c), which resamples to the board's 48 kHz
 * stereo S16 and mixes it with SoundPool voices and MediaPlayer tracks on one
 * device. A stream's format is S16 or float32 (both are what oboe and SDL ask
 * for); I16 and FLOAT are converted on the way in, exactly like the OpenSL ES
 * player does. Frames a data callback returns are counted from the sink, so
 * getFramesWritten/getTimestamp report the stream's own clock instead of the
 * app's.
 *
 * Deliberate limits, each logged once: capture (direction INPUT) is not part
 * of the shim, rates the board's codec cannot play (below 8 kHz or above
 * 48 kHz) are refused with AAUDIO_ERROR_INVALID_RATE so an app lands on a
 * rate it can hear, and channel counts are mono or stereo.
 *
 * ABI notes: the API is plain C (aaudio/AAudio.h). The enums below are
 * byte-for-byte the NDK's values, because apps compare against them.
 */

#define _GNU_SOURCE
#include <pthread.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "actbridge.h" /* ANDROIDRT_EXPORT */
#include "wavmix.h"    /* the one 48 kHz stereo sink every path feeds */

#define ALogF(...) fprintf(stderr, "[androidrt][audio] aaudio: " __VA_ARGS__)

typedef int32_t aaudio_result_t;

/* Spelled out one by one: AAudio.h counts *down* from -900, and C would
 * count these up if the values were left implicit. The gaps are the platform's
 * own (there is no -897, -894, -893, -891): an app does not compare these codes
 * by name, it compares them by value — oboe's C++ turns an AAudio result into
 * its own `Result` and its Rust side then looks that value up in a generated
 * table with `unwrap()`, so a code one off the platform's is not "an error the
 * app handles", it is a panic. */
enum {
    AAUDIO_OK = 0,
    AAUDIO_ERROR_BASE = -900,
    AAUDIO_ERROR_DISCONNECTED = -899,
    AAUDIO_ERROR_ILLEGAL_ARGUMENT = -898,
    AAUDIO_ERROR_INTERNAL = -896,
    AAUDIO_ERROR_INVALID_STATE = -895,
    AAUDIO_ERROR_INVALID_HANDLE = -892,
    AAUDIO_ERROR_UNIMPLEMENTED = -890,
    AAUDIO_ERROR_UNAVAILABLE = -889,
    AAUDIO_ERROR_NO_FREE_HANDLES = -888,
    AAUDIO_ERROR_NO_MEMORY = -887,
    AAUDIO_ERROR_NULL = -886,
    AAUDIO_ERROR_TIMEOUT = -885,
    AAUDIO_ERROR_WOULD_BLOCK = -884,
    AAUDIO_ERROR_INVALID_FORMAT = -883,
    AAUDIO_ERROR_OUT_OF_RANGE = -882,
    AAUDIO_ERROR_NO_SERVICE = -881,
    AAUDIO_ERROR_INVALID_RATE = -880
};

enum { AAUDIO_FORMAT_INVALID = -1, AAUDIO_FORMAT_UNSPECIFIED = 0,
       AAUDIO_FORMAT_PCM_I16 = 1, AAUDIO_FORMAT_PCM_FLOAT = 2,
       AAUDIO_FORMAT_PCM_I24_PACKED = 3, AAUDIO_FORMAT_PCM_I32 = 4 };

enum { AAUDIO_DIRECTION_OUTPUT = 0, AAUDIO_DIRECTION_INPUT = 1 };
enum { AAUDIO_SHARING_MODE_EXCLUSIVE = 0, AAUDIO_SHARING_MODE_SHARED = 1 };
enum { AAUDIO_PERFORMANCE_MODE_NONE = 10, AAUDIO_PERFORMANCE_MODE_POWER_SAVING = 11,
       AAUDIO_PERFORMANCE_MODE_LOW_LATENCY = 12 };
enum { AAUDIO_STREAM_STATE_UNINITIALIZED = 0, AAUDIO_STREAM_STATE_UNKNOWN,
       AAUDIO_STREAM_STATE_OPEN, AAUDIO_STREAM_STATE_STARTING,
       AAUDIO_STREAM_STATE_STARTED, AAUDIO_STREAM_STATE_PAUSING,
       AAUDIO_STREAM_STATE_PAUSED, AAUDIO_STREAM_STATE_STOPPING,
       AAUDIO_STREAM_STATE_STOPPED, AAUDIO_STREAM_STATE_CLOSING,
       AAUDIO_STREAM_STATE_CLOSED, AAUDIO_STREAM_STATE_DISCONNECTED };
enum { AAUDIO_API_UNSPECIFIED = 0, AAUDIO_API_LEGACY = 1, AAUDIO_API_MMAP = 2 };
enum { AAUDIO_UNSPECIFIED = 0 };
enum { AAUDIO_USAGE_MEDIA = 1, AAUDIO_CONTENT_TYPE_MUSIC = 2 };

#define APAK_MIN_RATE 8000
#define APAK_MAX_RATE 48000

typedef struct AAudioStream AAudioStream;

typedef void (*AAudioStream_dataCallback)(AAudioStream *stream, void *userData, void *audioData,
                                          int32_t numFrames);
typedef void (*AAudioStream_errorCallback)(AAudioStream *stream, void *userData, aaudio_result_t error);

typedef struct AAudioTimestamp {
    int64_t framePosition;
    int64_t timeNanoseconds;
} AAudioTimestamp;

/* ── builder ───────────────────────────────────────────────────────────── */

struct AAudioStreamBuilder {
    int32_t deviceId;
    int32_t direction;
    int32_t sharingMode;
    int32_t format;
    int32_t sampleRate;
    int32_t channelCount;
    int32_t bufferCapacity;
    int32_t framesPerDataCallback;
    int32_t performanceMode;
    int32_t usage, contentType, inputPreset, allowedCapturePolicy;
    bool privacySensitive;
    int32_t sessionId;
    bool channelConversionAllowed, formatConversionAllowed;
    int32_t sampleRateConversionQuality;
    AAudioStream_dataCallback dataCallback;
    void *dataUser;
    AAudioStream_errorCallback errorCallback;
    void *errorUser;
};

/* ── stream ────────────────────────────────────────────────────────────── */

#define APAK_STREAM_MAGIC 0x41415544u /* "AAUD" */

struct AAudioStream {
    uint32_t magic;
    pthread_mutex_t lock;
    pthread_cond_t cv;    /* state changes, and write() waiting for room */
    int32_t state;

    /* configuration, fixed at open */
    int32_t direction, sharingMode, format, performanceMode, usage, contentType, inputPreset;
    int32_t sampleRate, channelCount, deviceId, sessionId;
    int32_t framesPerBurst, framesPerDataCallback, bufferCapacity, bufferSize;
    int32_t bytesPerSample; /* 2 = S16, 4 = float32 */
    int feed;               /* mixer feed id, 0 when no slot was free */

    AAudioStream_dataCallback dataCallback;
    void *dataUser;
    AAudioStream_errorCallback errorCallback;
    void *errorUser;

    uint8_t *burstBuf; /* the callback's landing pad (framesPerDataCallback) */

    pthread_t worker;
    int workerStarted;
    int quit;
    int dying;
    int64_t framesWritten; /* frames handed to the sink, the stream's clock */
    int64_t tsFrame;
    int64_t tsNanos;
};

static int isStream(struct AAudioStream *s) { return s && s->magic == APAK_STREAM_MAGIC; }

static const char *stateName(int32_t st) {
    switch (st) {
        case AAUDIO_STREAM_STATE_UNINITIALIZED: return "UNINITIALIZED";
        case AAUDIO_STREAM_STATE_UNKNOWN: return "UNKNOWN";
        case AAUDIO_STREAM_STATE_OPEN: return "OPEN";
        case AAUDIO_STREAM_STATE_STARTING: return "STARTING";
        case AAUDIO_STREAM_STATE_STARTED: return "STARTED";
        case AAUDIO_STREAM_STATE_PAUSING: return "PAUSING";
        case AAUDIO_STREAM_STATE_PAUSED: return "PAUSED";
        case AAUDIO_STREAM_STATE_STOPPING: return "STOPPING";
        case AAUDIO_STREAM_STATE_STOPPED: return "STOPPED";
        case AAUDIO_STREAM_STATE_CLOSING: return "CLOSING";
        case AAUDIO_STREAM_STATE_CLOSED: return "CLOSED";
        case AAUDIO_STREAM_STATE_DISCONNECTED: return "DISCONNECTED";
        default: return "?";
    }
}

static int64_t monotonicNanos(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000ll + ts.tv_nsec;
}

static void sleepNanos(int64_t ns) {
    if (ns <= 0) return;
    struct timespec ts;
    ts.tv_sec = (time_t)(ns / 1000000000ll);
    ts.tv_nsec = (long)(ns % 1000000000ll);
    nanosleep(&ts, NULL);
}

/* ── PCM into the mixer feed ───────────────────────────────────────────── */

/* Hands up to `frames` frames to the feed, converting float32 to the S16 the
 * mixer takes. Returns the frames the feed accepted; a full ring returns 0
 * and the caller decides how long to keep trying. */
static int32_t pushFrames(struct AAudioStream *s, const void *data, int32_t frames) {
    int32_t done = 0;
    while (done < frames) {
        int32_t n = frames - done;
        int got;
        if (n > 1024) n = 1024;
        if (s->bytesPerSample == 4) {
            const float *src = (const float *)data + (size_t)done * (size_t)s->channelCount;
            int16_t tmp[2048];
            size_t i, samples = (size_t)n * (size_t)s->channelCount;
            for (i = 0; i < samples; i++) {
                float v = src[i];
                if (v > 1.0f) v = 1.0f;
                if (v < -1.0f) v = -1.0f;
                tmp[i] = (int16_t)(v * 32767.0f);
            }
            got = apak_wavmixFeedWrite(s->feed, tmp, n);
        } else {
            got = apak_wavmixFeedWrite(s->feed,
                                       (const int16_t *)data + (size_t)done * (size_t)s->channelCount, n);
        }
        if (got <= 0) break;
        done += got;
    }
    return done;
}

/* Pushes a block, waiting for the sink at the stream's own rate when the ring
 * is full (that wait is the pacing a device imposes anyway). Without a feed
 * slot the block is paced silently, so an app's clock stays truthful. */
static int32_t devWrite(struct AAudioStream *s, const void *data, int32_t frames) {
    int64_t frameNs = 1000000000ll / (s->sampleRate > 0 ? s->sampleRate : 48000);
    if (!s->feed) {
        sleepNanos(frameNs * frames);
        return frames;
    }
    int32_t done = 0;
    while (done < frames) {
        if (s->quit) break; /* close() while the sink is full: stop pushing */
        int32_t got = pushFrames(s, (const uint8_t *)data + (size_t)done * (size_t)s->bytesPerSample *
                                                     (size_t)s->channelCount,
                                 frames - done);
        if (got > 0) {
            done += got;
            continue;
        }
        sleepNanos(frameNs * 2);
    }
    return done;
}

/* The stream's clock: frames handed to the sink, stamped with the monotonic
 * time they went out. Called with the lock held. */
static void stampProgress(struct AAudioStream *s, int32_t frames) {
    if (frames <= 0) return;
    s->framesWritten += frames;
    s->tsFrame = s->framesWritten;
    s->tsNanos = monotonicNanos();
}

/* ── the data-callback thread ──────────────────────────────────────────── */

static void *streamThread(void *arg) {
    struct AAudioStream *s = (struct AAudioStream *)arg;
    pthread_mutex_lock(&s->lock);
    for (;;) {
        while (!s->quit && s->state != AAUDIO_STREAM_STATE_STARTED) pthread_cond_wait(&s->cv, &s->lock);
        if (s->quit) break;
        int32_t frames = s->framesPerDataCallback;

        if (s->dataCallback) {
            memset(s->burstBuf, 0, (size_t)frames * (size_t)s->bytesPerSample * (size_t)s->channelCount);
            pthread_mutex_unlock(&s->lock);
            s->dataCallback(s, s->dataUser, s->burstBuf, frames);
            pthread_mutex_lock(&s->lock);
            /* close() from inside the callback: the feed is already gone, so
             * nothing may be pushed and this thread owns the free. */
            if (!s->quit) {
                pthread_mutex_unlock(&s->lock);
                int32_t got = devWrite(s, s->burstBuf, frames);
                pthread_mutex_lock(&s->lock);
                stampProgress(s, got);
            }
        } else {
            /* A stream the app writes itself still has a device clock. */
            pthread_mutex_unlock(&s->lock);
            sleepNanos((int64_t)frames * 1000000000ll / s->sampleRate);
            pthread_mutex_lock(&s->lock);
        }
    }
    int dying = s->dying;
    pthread_mutex_unlock(&s->lock);
    if (dying) {
        s->magic = 0;
        free(s->burstBuf);
        pthread_cond_destroy(&s->cv);
        pthread_mutex_destroy(&s->lock);
        free(s);
    }
    return NULL;
}

/* ── builder setters ───────────────────────────────────────────────────── */

#define SETTER(Name, field, type)                                                     \
    ANDROIDRT_EXPORT void AAudioStreamBuilder_set##Name(struct AAudioStreamBuilder *b, \
                                                        type value) {                  \
        if (b) b->field = (int32_t)value;                                              \
    }

ANDROIDRT_EXPORT aaudio_result_t AAudio_createStreamBuilder(struct AAudioStreamBuilder **out) {
    struct AAudioStreamBuilder *b;
    if (!out) return AAUDIO_ERROR_NULL;
    *out = NULL;
    b = (struct AAudioStreamBuilder *)calloc(1, sizeof *b);
    if (!b) return AAUDIO_ERROR_NO_MEMORY;
    b->direction = AAUDIO_DIRECTION_OUTPUT;
    b->sharingMode = AAUDIO_SHARING_MODE_SHARED;
    b->format = AAUDIO_FORMAT_UNSPECIFIED;
    b->performanceMode = AAUDIO_PERFORMANCE_MODE_NONE;
    b->usage = AAUDIO_USAGE_MEDIA;
    b->contentType = AAUDIO_CONTENT_TYPE_MUSIC;
    b->sessionId = -1;
    b->framesPerDataCallback = AAUDIO_UNSPECIFIED;
    *out = b;
    return AAUDIO_OK;
}

ANDROIDRT_EXPORT void AAudioStreamBuilder_delete(struct AAudioStreamBuilder *b) { free(b); }

SETTER(DeviceId, deviceId, int32_t)
SETTER(Direction, direction, int32_t)
SETTER(SharingMode, sharingMode, int32_t)
SETTER(Format, format, int32_t)
SETTER(SampleRate, sampleRate, int32_t)
SETTER(ChannelCount, channelCount, int32_t)
SETTER(BufferCapacityInFrames, bufferCapacity, int32_t)
SETTER(PerformanceMode, performanceMode, int32_t)
SETTER(Usage, usage, int32_t)
SETTER(ContentType, contentType, int32_t)
SETTER(InputPreset, inputPreset, int32_t)
SETTER(AllowedCapturePolicy, allowedCapturePolicy, int32_t)
SETTER(SessionId, sessionId, int32_t)
SETTER(SampleRateConversionQuality, sampleRateConversionQuality, int32_t)
SETTER(FramesPerDataCallback, framesPerDataCallback, int32_t)

ANDROIDRT_EXPORT void AAudioStreamBuilder_setPrivacySensitive(struct AAudioStreamBuilder *b, bool on) {
    if (b) b->privacySensitive = on;
}
ANDROIDRT_EXPORT void AAudioStreamBuilder_setChannelConversionAllowed(struct AAudioStreamBuilder *b, bool on) {
    if (b) b->channelConversionAllowed = on;
}
ANDROIDRT_EXPORT void AAudioStreamBuilder_setFormatConversionAllowed(struct AAudioStreamBuilder *b, bool on) {
    if (b) b->formatConversionAllowed = on;
}
ANDROIDRT_EXPORT void AAudioStreamBuilder_setPackageName(struct AAudioStreamBuilder *b, const char *name) {
    (void)b;
    (void)name; /* recorded on a device; nothing here routes by package */
}
ANDROIDRT_EXPORT void AAudioStreamBuilder_setAttributionTag(struct AAudioStreamBuilder *b, const char *tag) {
    (void)b;
    (void)tag;
}
ANDROIDRT_EXPORT void AAudioStreamBuilder_setDataCallback(struct AAudioStreamBuilder *b,
                                                          AAudioStream_dataCallback cb, void *userData) {
    if (!b) return;
    b->dataCallback = cb;
    b->dataUser = userData;
}
ANDROIDRT_EXPORT void AAudioStreamBuilder_setErrorCallback(struct AAudioStreamBuilder *b,
                                                           AAudioStream_errorCallback cb, void *userData) {
    if (!b) return;
    b->errorCallback = cb;
    b->errorUser = userData;
}

/* ── open ──────────────────────────────────────────────────────────────── */

ANDROIDRT_EXPORT aaudio_result_t AAudioStreamBuilder_openStream(struct AAudioStreamBuilder *b,
                                                               struct AAudioStream **out) {
    struct AAudioStream *s;
    int32_t format, rate, channels;
    if (!out) return AAUDIO_ERROR_NULL;
    *out = NULL;
    if (!b) return AAUDIO_ERROR_NULL;

    if (b->direction != AAUDIO_DIRECTION_OUTPUT) {
        ALogF("capture (direction %d) is not part of this shim — no stream opened\n", (int)b->direction);
        return AAUDIO_ERROR_UNIMPLEMENTED;
    }
    format = b->format;
    if (format == AAUDIO_FORMAT_UNSPECIFIED) format = AAUDIO_FORMAT_PCM_FLOAT; /* AAudio's output default */
    if (format != AAUDIO_FORMAT_PCM_I16 && format != AAUDIO_FORMAT_PCM_FLOAT) {
        ALogF("format %d is not wired (S16 and float32 are)\n", (int)b->format);
        return AAUDIO_ERROR_INVALID_FORMAT;
    }
    rate = b->sampleRate == AAUDIO_UNSPECIFIED ? 48000 : b->sampleRate;
    if (rate < APAK_MIN_RATE || rate > APAK_MAX_RATE) {
        ALogF("sample rate %d is outside %d..%d Hz — the board's codec cannot play it\n", (int)rate,
              APAK_MIN_RATE, APAK_MAX_RATE);
        return AAUDIO_ERROR_INVALID_RATE;
    }
    channels = b->channelCount == AAUDIO_UNSPECIFIED ? 2 : b->channelCount;
    if (channels != 1 && channels != 2) {
        ALogF("%d channels are not wired (mono and stereo are)\n", (int)channels);
        return AAUDIO_ERROR_ILLEGAL_ARGUMENT;
    }

    s = (struct AAudioStream *)calloc(1, sizeof *s);
    if (!s) return AAUDIO_ERROR_NO_MEMORY;
    s->magic = APAK_STREAM_MAGIC;
    s->state = AAUDIO_STREAM_STATE_OPEN;
    pthread_mutex_init(&s->lock, NULL);
    pthread_cond_init(&s->cv, NULL);

    s->direction = AAUDIO_DIRECTION_OUTPUT;
    s->sharingMode = b->sharingMode;
    s->format = format;
    s->performanceMode = b->performanceMode;
    s->usage = b->usage;
    s->contentType = b->contentType;
    s->inputPreset = b->inputPreset;
    s->sampleRate = rate;
    s->channelCount = channels;
    s->deviceId = b->deviceId ? b->deviceId : 0;
    s->sessionId = b->sessionId >= 0 ? b->sessionId : -1;
    s->bytesPerSample = format == AAUDIO_FORMAT_PCM_FLOAT ? 4 : 2;
    s->framesPerBurst = rate / 200; /* 5 ms, what AAudio sizes a burst to */
    if (s->framesPerBurst < 16) s->framesPerBurst = 16;
    s->framesPerDataCallback = b->framesPerDataCallback > 0 ? b->framesPerDataCallback : s->framesPerBurst;
    s->bufferCapacity = b->bufferCapacity > 0 ? b->bufferCapacity : s->framesPerBurst * 2;
    s->bufferSize = s->bufferCapacity;
    s->dataCallback = b->dataCallback;
    s->dataUser = b->dataUser;
    s->errorCallback = b->errorCallback;
    s->errorUser = b->errorUser;
    s->burstBuf = (uint8_t *)calloc((size_t)s->framesPerDataCallback * (size_t)s->bytesPerSample *
                                        (size_t)channels,
                                    1);
    if (!s->burstBuf) {
        pthread_cond_destroy(&s->cv);
        pthread_mutex_destroy(&s->lock);
        free(s);
        return AAUDIO_ERROR_NO_MEMORY;
    }

    /* The one sink: this stream's PCM is mixed with every other path. */
    s->feed = apak_wavmixFeedOpen(rate, channels);
    if (s->feed)
        ALogF("stream open: %d Hz, %d ch, %s → mixer feed %d%s\n", (int)rate, (int)channels,
              format == AAUDIO_FORMAT_PCM_FLOAT ? "float32" : "S16", s->feed,
              b->dataCallback ? " (data callback)" : " (app writes)");
    else
        ALogF("stream open: %d Hz, %d ch — no mixer feed slot left, pacing silent\n", (int)rate,
              (int)channels);

    *out = s;
    return AAUDIO_OK;
}

/* ── stream state ──────────────────────────────────────────────────────── */

static aaudio_result_t setState(struct AAudioStream *s, int32_t state) {
    pthread_mutex_lock(&s->lock);
    s->state = state;
    if (s->feed) apak_wavmixFeedSetPlaying(s->feed, state == AAUDIO_STREAM_STATE_STARTED);
    pthread_cond_broadcast(&s->cv);
    pthread_mutex_unlock(&s->lock);
    ALogF("state → %s\n", stateName(state));
    return AAUDIO_OK;
}

/* Start/stop the callback thread lazily so an app that never plays opens no
 * thread at all. Called with no lock held. */
static aaudio_result_t ensureThread(struct AAudioStream *s) {
    pthread_mutex_lock(&s->lock);
    if (!s->workerStarted && !s->quit) {
        if (pthread_create(&s->worker, NULL, streamThread, s) != 0) {
            pthread_mutex_unlock(&s->lock);
            ALogF("pthread_create for the stream thread failed\n");
            return AAUDIO_ERROR_INTERNAL;
        }
        s->workerStarted = 1;
    }
    pthread_mutex_unlock(&s->lock);
    return AAUDIO_OK;
}

ANDROIDRT_EXPORT aaudio_result_t AAudioStream_requestStart(struct AAudioStream *s) {
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    aaudio_result_t rc = ensureThread(s);
    if (rc != AAUDIO_OK) return rc;
    return setState(s, AAUDIO_STREAM_STATE_STARTED);
}

ANDROIDRT_EXPORT aaudio_result_t AAudioStream_requestPause(struct AAudioStream *s) {
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    return setState(s, AAUDIO_STREAM_STATE_PAUSED);
}

ANDROIDRT_EXPORT aaudio_result_t AAudioStream_requestStop(struct AAudioStream *s) {
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    return setState(s, AAUDIO_STREAM_STATE_STOPPED);
}

/* AAudio's flush discards what the device has not played yet. The mixer ring
 * holds at most 64 ms, so draining it by hand would drop other streams' PCM
 * too; the stream simply stops feeding and resumes on the next callback. */
ANDROIDRT_EXPORT aaudio_result_t AAudioStream_requestFlush(struct AAudioStream *s) {
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    return AAUDIO_OK;
}

ANDROIDRT_EXPORT int32_t AAudioStream_getState(struct AAudioStream *s) {
    if (!isStream(s)) return AAUDIO_STREAM_STATE_UNINITIALIZED;
    pthread_mutex_lock(&s->lock);
    int32_t st = s->state;
    pthread_mutex_unlock(&s->lock);
    return st;
}

ANDROIDRT_EXPORT aaudio_result_t AAudioStream_waitForStateChange(struct AAudioStream *s,
                                                                 int32_t currentState,
                                                                 int32_t *nextState,
                                                                 int64_t timeoutNanoseconds) {
    int64_t deadline;
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    if (timeoutNanoseconds < 0) timeoutNanoseconds = 0;
    deadline = monotonicNanos() + timeoutNanoseconds;

    pthread_mutex_lock(&s->lock);
    while (s->state == currentState) {
        if (monotonicNanos() >= deadline) {
            pthread_mutex_unlock(&s->lock);
            return AAUDIO_ERROR_TIMEOUT;
        }
        struct timespec ts;
        int64_t left = deadline - monotonicNanos();
        if (left > 20000000ll) left = 20000000ll; /* wake up to re-check the deadline */
        clock_gettime(CLOCK_REALTIME, &ts);
        ts.tv_nsec += (long)(left % 1000000000ll);
        ts.tv_sec += (time_t)(left / 1000000000ll) + (ts.tv_nsec >= 1000000000l ? 1 : 0);
        if (ts.tv_nsec >= 1000000000l) ts.tv_nsec -= 1000000000l;
        pthread_cond_timedwait(&s->cv, &s->lock, &ts);
    }
    if (nextState) *nextState = s->state;
    pthread_mutex_unlock(&s->lock);
    return AAUDIO_OK;
}

ANDROIDRT_EXPORT aaudio_result_t AAudioStream_close(struct AAudioStream *s) {
    int self;
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;

    pthread_mutex_lock(&s->lock);
    if (s->state == AAUDIO_STREAM_STATE_CLOSED || s->state == AAUDIO_STREAM_STATE_CLOSING) {
        pthread_mutex_unlock(&s->lock);
        return AAUDIO_ERROR_INVALID_STATE;
    }
    s->state = AAUDIO_STREAM_STATE_CLOSING;
    s->quit = 1;
    self = s->workerStarted && pthread_equal(pthread_self(), s->worker);
    if (self) s->dying = 1; /* freed by the thread once this callback returns */
    pthread_cond_broadcast(&s->cv);
    pthread_mutex_unlock(&s->lock);

    if (s->feed) apak_wavmixFeedClose(s->feed);
    s->feed = 0;

    if (s->workerStarted && !self) pthread_join(s->worker, NULL);
    if (self) return AAUDIO_OK; /* the stream thread frees the object */

    s->state = AAUDIO_STREAM_STATE_CLOSED;
    s->magic = 0;
    free(s->burstBuf);
    pthread_cond_destroy(&s->cv);
    pthread_mutex_destroy(&s->lock);
    free(s);
    return AAUDIO_OK;
}

/* AAudio 30's release(): closes the handle but keeps the stream's resources
 * until close(). The shim has nothing to defer, so it is a close. */
ANDROIDRT_EXPORT aaudio_result_t AAudioStream_release(struct AAudioStream *s) {
    return AAudioStream_close(s);
}

/* ── the app's own writes ──────────────────────────────────────────────── */

ANDROIDRT_EXPORT aaudio_result_t AAudioStream_write(struct AAudioStream *s, const void *buffer,
                                                    int32_t numFrames, int64_t timeoutNanoseconds) {
    int64_t deadline;
    int32_t done = 0;
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    if (!buffer || numFrames < 0) return AAUDIO_ERROR_ILLEGAL_ARGUMENT;
    if (numFrames == 0) return 0;
    if (s->state == AAUDIO_STREAM_STATE_CLOSED || s->state == AAUDIO_STREAM_STATE_CLOSING)
        return AAUDIO_ERROR_INVALID_STATE;
    if (timeoutNanoseconds < 0) timeoutNanoseconds = 0;
    deadline = monotonicNanos() + timeoutNanoseconds;

    while (done < numFrames) {
        int32_t got = pushFrames(s, (const uint8_t *)buffer +
                                        (size_t)done * (size_t)s->bytesPerSample * (size_t)s->channelCount,
                                 numFrames - done);
        if (got > 0) {
            done += got;
            continue;
        }
        if (monotonicNanos() >= deadline) {
            if (done == 0) return AAUDIO_ERROR_TIMEOUT;
            break;
        }
        sleepNanos(2000000ll);
    }

    pthread_mutex_lock(&s->lock);
    stampProgress(s, done);
    pthread_mutex_unlock(&s->lock);
    return done;
}

/* SDL2's aaudio driver resolves every entry point at open time, so a read that
 * does not exist fails the *output* stream too ("Couldn't load AAUDIO function
 * AAudioStream_read"). The sink has no input side: a read is the documented
 * capture refusal, never silence passed off as recorded audio. */
ANDROIDRT_EXPORT aaudio_result_t AAudioStream_read(struct AAudioStream *s, void *buffer,
                                                   int32_t numFrames, int64_t timeoutNanoseconds) {
    (void)buffer;
    (void)numFrames;
    (void)timeoutNanoseconds;
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    return AAUDIO_ERROR_UNIMPLEMENTED;
}

/* ── getters ───────────────────────────────────────────────────────────── */

ANDROIDRT_EXPORT int32_t AAudioStream_getFormat(struct AAudioStream *s) {
    return isStream(s) ? s->format : AAUDIO_FORMAT_INVALID;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getSampleRate(struct AAudioStream *s) {
    return isStream(s) ? s->sampleRate : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getChannelCount(struct AAudioStream *s) {
    return isStream(s) ? s->channelCount : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getDeviceId(struct AAudioStream *s) {
    return isStream(s) ? s->deviceId : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getDirection(struct AAudioStream *s) {
    return isStream(s) ? s->direction : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getSharingMode(struct AAudioStream *s) {
    return isStream(s) ? s->sharingMode : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getPerformanceMode(struct AAudioStream *s) {
    return isStream(s) ? s->performanceMode : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getUsage(struct AAudioStream *s) {
    return isStream(s) ? s->usage : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getContentType(struct AAudioStream *s) {
    return isStream(s) ? s->contentType : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getInputPreset(struct AAudioStream *s) {
    return isStream(s) ? s->inputPreset : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getSessionId(struct AAudioStream *s) {
    return isStream(s) ? s->sessionId : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getBufferCapacityInFrames(struct AAudioStream *s) {
    return isStream(s) ? s->bufferCapacity : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getBufferSizeInFrames(struct AAudioStream *s) {
    return isStream(s) ? s->bufferSize : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT aaudio_result_t AAudioStream_setBufferSizeInFrames(struct AAudioStream *s,
                                                                    int32_t frames) {
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    if (frames <= 0 || frames > s->bufferCapacity) return AAUDIO_ERROR_OUT_OF_RANGE;
    pthread_mutex_lock(&s->lock);
    s->bufferSize = frames;
    pthread_mutex_unlock(&s->lock);
    return frames;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getFramesPerBurst(struct AAudioStream *s) {
    return isStream(s) ? s->framesPerBurst : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getFramesPerDataCallback(struct AAudioStream *s) {
    return isStream(s) ? s->framesPerDataCallback : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getXRunCount(struct AAudioStream *s) {
    return isStream(s) ? 0 : AAUDIO_ERROR_INVALID_HANDLE; /* the mixer never overruns */
}
ANDROIDRT_EXPORT int32_t AAudioStream_getAudioApi(struct AAudioStream *s) {
    return isStream(s) ? AAUDIO_API_LEGACY : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT bool AAudioStream_isMMapEnabled(struct AAudioStream *s) {
    (void)s;
    return false; /* ALSA via the mixer, not an MMAP service stream */
}
ANDROIDRT_EXPORT bool AAudioStream_isMMapUsed(struct AAudioStream *s) { (void)s; return false; }
ANDROIDRT_EXPORT int32_t AAudioStream_getHardwareChannelCount(struct AAudioStream *s) {
    return isStream(s) ? 2 : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getHardwareSampleRate(struct AAudioStream *s) {
    return isStream(s) ? APAK_WAVMIX_RATE : AAUDIO_ERROR_INVALID_HANDLE;
}
ANDROIDRT_EXPORT int32_t AAudioStream_getHardwareFormat(struct AAudioStream *s) {
    return isStream(s) ? AAUDIO_FORMAT_PCM_I16 : AAUDIO_FORMAT_INVALID;
}

ANDROIDRT_EXPORT int64_t AAudioStream_getFramesWritten(struct AAudioStream *s) {
    int64_t n;
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    pthread_mutex_lock(&s->lock);
    n = s->framesWritten;
    pthread_mutex_unlock(&s->lock);
    return n;
}

ANDROIDRT_EXPORT int64_t AAudioStream_getFramesRead(struct AAudioStream *s) {
    /* An output stream's device clock is what getFramesWritten counts: every
     * frame is handed to the sink as the callback returns it. */
    return AAudioStream_getFramesWritten(s);
}

ANDROIDRT_EXPORT aaudio_result_t AAudioStream_getTimestamp(struct AAudioStream *s, int32_t clockid,
                                                           AAudioTimestamp *timestamp) {
    /* Two ABIs wear this name. API 26/27's getTimestamp takes
     * (stream, clockid, int64_t *framePosition, int64_t *timeNanoseconds) and
     * SDL2's AAudio backend still calls that shape, with the second pointer in
     * x3; API 28+ replaced them with one AAudioTimestamp out-parameter. Writing
     * a 16-byte struct when the caller passed two 8-byte slots in separate
     * stack words runs over whatever sits after the first one — for SDL that is
     * the caller's stack canary. Read x3 at entry to tell the shapes apart. */
    uintptr_t legacyTime = 0;
#if defined(__aarch64__)
    __asm__ volatile("mov %0, x3" : "=r"(legacyTime));
#endif
    int64_t frame, nanos;
    (void)clockid; /* the shim's stamp is CLOCK_MONOTONIC, AAudio's default */
    if (!isStream(s)) return AAUDIO_ERROR_INVALID_HANDLE;
    if (!timestamp) return AAUDIO_ERROR_NULL;
    pthread_mutex_lock(&s->lock);
    if (s->tsFrame == 0) {
        /* A stream that has been started but whose first callback has not
         * returned yet still has a clock: it is the frames the sink has been
         * fed. Only a stream that has never run is INVALID_STATE, which is what
         * a caller polls for after start(). (cpal's oboe callback reads this
         * stamp on every data callback.) */
        if (s->framesWritten == 0) {
            pthread_mutex_unlock(&s->lock);
            return AAUDIO_ERROR_INVALID_STATE; /* nothing has been played yet */
        }
        frame = s->framesWritten;
        nanos = monotonicNanos();
    } else {
        frame = s->tsFrame;
        nanos = s->tsNanos;
    }
    pthread_mutex_unlock(&s->lock);
    if (legacyTime) { /* API 26/27: two separate 64-bit out-parameters */
        *(int64_t *)(void *)timestamp = frame;
        *(int64_t *)legacyTime = nanos;
    } else { /* API 28+: one AAudioTimestamp */
        timestamp->framePosition = frame;
        timestamp->timeNanoseconds = nanos;
    }
    return AAUDIO_OK;
}

/* ── the two text helpers every app logs with ──────────────────────────── */

ANDROIDRT_EXPORT const char *AAudio_convertResultToText(aaudio_result_t result) {
    switch (result) {
        case AAUDIO_OK: return "AAUDIO_OK";
        case AAUDIO_ERROR_DISCONNECTED: return "AAUDIO_ERROR_DISCONNECTED";
        case AAUDIO_ERROR_ILLEGAL_ARGUMENT: return "AAUDIO_ERROR_ILLEGAL_ARGUMENT";
        case AAUDIO_ERROR_INTERNAL: return "AAUDIO_ERROR_INTERNAL";
        case AAUDIO_ERROR_INVALID_STATE: return "AAUDIO_ERROR_INVALID_STATE";
        case AAUDIO_ERROR_INVALID_HANDLE: return "AAUDIO_ERROR_INVALID_HANDLE";
        case AAUDIO_ERROR_UNIMPLEMENTED: return "AAUDIO_ERROR_UNIMPLEMENTED";
        case AAUDIO_ERROR_UNAVAILABLE: return "AAUDIO_ERROR_UNAVAILABLE";
        case AAUDIO_ERROR_NO_FREE_HANDLES: return "AAUDIO_ERROR_NO_FREE_HANDLES";
        case AAUDIO_ERROR_NO_MEMORY: return "AAUDIO_ERROR_NO_MEMORY";
        case AAUDIO_ERROR_NULL: return "AAUDIO_ERROR_NULL";
        case AAUDIO_ERROR_TIMEOUT: return "AAUDIO_ERROR_TIMEOUT";
        case AAUDIO_ERROR_WOULD_BLOCK: return "AAUDIO_ERROR_WOULD_BLOCK";
        case AAUDIO_ERROR_INVALID_FORMAT: return "AAUDIO_ERROR_INVALID_FORMAT";
        case AAUDIO_ERROR_OUT_OF_RANGE: return "AAUDIO_ERROR_OUT_OF_RANGE";
        case AAUDIO_ERROR_NO_SERVICE: return "AAUDIO_ERROR_NO_SERVICE";
        case AAUDIO_ERROR_INVALID_RATE: return "AAUDIO_ERROR_INVALID_RATE";
        default: return "AAUDIO_ERROR_UNKNOWN";
    }
}

ANDROIDRT_EXPORT const char *AAudio_convertStreamStateToText(int32_t state) { return stateName(state); }
