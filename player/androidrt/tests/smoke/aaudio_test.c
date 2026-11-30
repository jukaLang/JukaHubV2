/* aaudio_test.c — libaaudio.so, driven the way a native title drives it.
 *
 * AAudio is what SDL2 (2.0.22+), oboe, cpal and miniaudio try before OpenSL
 * ES. The shim (src/aaudiosim.c) opens an output stream, calls the app's data
 * callback for every burst, and pushes what the app produced into the mixer's
 * pushed-PCM feed — the same 48 kHz stereo sink SoundPool voices, MediaPlayer
 * tracks and OpenSL ES players land in.
 *
 * This test is that whole path without a device: a builder configured like an
 * oboe stream (44.1 kHz mono S16, low latency, 256-frame callbacks), a sine
 * the callback generates itself, the mixer pulled by hand (WAVMIX_NO_THREAD=1)
 * so the level check is a number and not a stopwatch, and then the state
 * machine an app waits on (STARTED → PAUSED → STARTED → STOPPED → close), the
 * stream clock (getFramesWritten/getTimestamp), the write() path an app
 * without a callback uses (float32 stereo at 48 kHz), every refusal the shim
 * makes on purpose (96 kHz, capture, I32), and close() from inside the data
 * callback, which a stream that reaches its end does.
 *
 * Usage: aaudio_test            (from tests/smoke, after the build line)
 */
#define _GNU_SOURCE
#include <math.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "wavmix.h"

/* The shim's ABI, spelled the way AAudio.h declares it. */
typedef int32_t aaudio_result_t;
typedef struct AAudioStream AAudioStream;
typedef struct AAudioStreamBuilder AAudioStreamBuilder;
typedef void (*AAudioStream_dataCallback)(AAudioStream *stream, void *userData, void *audioData,
                                          int32_t numFrames);
typedef struct AAudioTimestamp {
    int64_t framePosition;
    int64_t timeNanoseconds;
} AAudioTimestamp;

/* The platform's values, which is the point: an app's audio glue (oboe's Rust
 * wrapper does) looks an error up in a generated table built from these, so
 * a code one off the platform's is a panic in the app, not an error it
 * handles. */
enum {
    AAUDIO_OK = 0,
    AAUDIO_ERROR_UNIMPLEMENTED = -890,
    AAUDIO_ERROR_INVALID_HANDLE = -892,
    AAUDIO_ERROR_INVALID_STATE = -895,
    AAUDIO_ERROR_INVALID_FORMAT = -883,
    AAUDIO_ERROR_INVALID_RATE = -880
};
enum { AAUDIO_FORMAT_PCM_I16 = 1, AAUDIO_FORMAT_PCM_FLOAT = 2, AAUDIO_FORMAT_PCM_I32 = 4 };
enum { AAUDIO_DIRECTION_OUTPUT = 0, AAUDIO_DIRECTION_INPUT = 1 };
enum { AAUDIO_SHARING_MODE_SHARED = 1 };
enum { AAUDIO_PERFORMANCE_MODE_LOW_LATENCY = 12 };
enum { AAUDIO_STREAM_STATE_OPEN = 2, AAUDIO_STREAM_STATE_STARTED = 4,
       AAUDIO_STREAM_STATE_PAUSED = 6, AAUDIO_STREAM_STATE_STOPPED = 8 };

aaudio_result_t AAudio_createStreamBuilder(AAudioStreamBuilder **out);
void AAudioStreamBuilder_delete(AAudioStreamBuilder *b);
void AAudioStreamBuilder_setFormat(AAudioStreamBuilder *b, int32_t format);
void AAudioStreamBuilder_setSampleRate(AAudioStreamBuilder *b, int32_t rate);
void AAudioStreamBuilder_setChannelCount(AAudioStreamBuilder *b, int32_t channels);
void AAudioStreamBuilder_setDirection(AAudioStreamBuilder *b, int32_t direction);
void AAudioStreamBuilder_setSharingMode(AAudioStreamBuilder *b, int32_t mode);
void AAudioStreamBuilder_setPerformanceMode(AAudioStreamBuilder *b, int32_t mode);
void AAudioStreamBuilder_setFramesPerDataCallback(AAudioStreamBuilder *b, int32_t frames);
void AAudioStreamBuilder_setDataCallback(AAudioStreamBuilder *b, AAudioStream_dataCallback cb,
                                         void *userData);
aaudio_result_t AAudioStreamBuilder_openStream(AAudioStreamBuilder *b, AAudioStream **out);
int32_t AAudioStream_getFormat(AAudioStream *s);
int32_t AAudioStream_getSampleRate(AAudioStream *s);
int32_t AAudioStream_getChannelCount(AAudioStream *s);
int32_t AAudioStream_getDirection(AAudioStream *s);
int32_t AAudioStream_getPerformanceMode(AAudioStream *s);
int32_t AAudioStream_getFramesPerBurst(AAudioStream *s);
int32_t AAudioStream_getFramesPerDataCallback(AAudioStream *s);
int32_t AAudioStream_getXRunCount(AAudioStream *s);
int64_t AAudioStream_getFramesWritten(AAudioStream *s);
int64_t AAudioStream_getFramesRead(AAudioStream *s);
aaudio_result_t AAudioStream_getTimestamp(AAudioStream *s, int32_t clockid, AAudioTimestamp *ts);
aaudio_result_t AAudioStream_requestStart(AAudioStream *s);
aaudio_result_t AAudioStream_requestPause(AAudioStream *s);
aaudio_result_t AAudioStream_requestStop(AAudioStream *s);
aaudio_result_t AAudioStream_waitForStateChange(AAudioStream *s, int32_t current, int32_t *next,
                                                int64_t timeoutNanos);
int32_t AAudioStream_getState(AAudioStream *s);
aaudio_result_t AAudioStream_write(AAudioStream *s, const void *buffer, int32_t frames,
                                   int64_t timeoutNanos);
aaudio_result_t AAudioStream_read(AAudioStream *s, void *buffer, int32_t frames,
                                  int64_t timeoutNanos);
aaudio_result_t AAudioStream_close(AAudioStream *s);
const char *AAudio_convertResultToText(aaudio_result_t result);
const char *AAudio_convertStreamStateToText(int32_t state);

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

static void sleepMs(int ms) {
    struct timespec ts = { 0, (long)ms * 1000000l };
    nanosleep(&ts, NULL);
}

/* Mixes `frames` of the sink and returns its RMS, so "audible" is a number. */
static double mixRms(int frames) {
    int16_t *buf = (int16_t *)calloc((size_t)frames * APAK_WAVMIX_CHANNELS, sizeof(int16_t));
    double sum = 0;
    int i, n;
    if (!buf) return -1;
    n = apak_wavmixMix(buf, frames);
    (void)n;
    for (i = 0; i < frames * APAK_WAVMIX_CHANNELS; i++) {
        double v = buf[i] / 32768.0;
        sum += v * v;
    }
    free(buf);
    return sqrt(sum / (double)(frames * APAK_WAVMIX_CHANNELS));
}

/* ── a data callback that generates a sine, like an app's mixer does ────── */

struct CallbackState {
    int calls;
    int closeAfter;   /* > 0: close the stream from inside this call      */
    double phase;
    int32_t rate;
    int32_t channels;
};

static void sineCallback(AAudioStream *stream, void *userData, void *audioData, int32_t frames) {
    struct CallbackState *st = (struct CallbackState *)userData;
    int16_t *out = (int16_t *)audioData;
    int32_t i;
    st->calls++;
    for (i = 0; i < frames; i++) {
        double s = 0.5 * sin(st->phase);
        st->phase += 2.0 * 3.14159265358979 * 440.0 / (double)st->rate;
        if (st->phase > 2.0 * 3.14159265358979) st->phase -= 2.0 * 3.14159265358979;
        int32_t ch;
        for (ch = 0; ch < st->channels; ch++) out[i * st->channels + ch] = (int16_t)(s * 32767.0);
    }
    if (st->closeAfter > 0 && st->calls == st->closeAfter) AAudioStream_close(stream);
}

int main(void) {
    AAudioStreamBuilder *b = NULL;
    AAudioStream *s = NULL;
    struct CallbackState st;
    aaudio_result_t rc;
    int i;

    memset(&st, 0, sizeof st);

    /* ── 1. an oboe-shaped builder: 44.1 kHz mono S16, low latency ─────── */
    rc = AAudio_createStreamBuilder(&b);
    check(rc == AAUDIO_OK && b != NULL, "AAudio_createStreamBuilder returns a builder", NULL);
    AAudioStreamBuilder_setDirection(b, AAUDIO_DIRECTION_OUTPUT);
    AAudioStreamBuilder_setSharingMode(b, AAUDIO_SHARING_MODE_SHARED);
    AAudioStreamBuilder_setFormat(b, AAUDIO_FORMAT_PCM_I16);
    AAudioStreamBuilder_setSampleRate(b, 44100);
    AAudioStreamBuilder_setChannelCount(b, 1);
    AAudioStreamBuilder_setPerformanceMode(b, AAUDIO_PERFORMANCE_MODE_LOW_LATENCY);
    AAudioStreamBuilder_setFramesPerDataCallback(b, 256);
    st.rate = 44100;
    st.channels = 1;
    AAudioStreamBuilder_setDataCallback(b, sineCallback, &st);
    rc = AAudioStreamBuilder_openStream(b, &s);
    check(rc == AAUDIO_OK && s != NULL, "openStream takes the app's own config", NULL);
    check(AAudioStream_getSampleRate(s) == 44100 && AAudioStream_getChannelCount(s) == 1 &&
              AAudioStream_getFormat(s) == AAUDIO_FORMAT_PCM_I16 &&
              AAudioStream_getDirection(s) == AAUDIO_DIRECTION_OUTPUT &&
              AAudioStream_getPerformanceMode(s) == AAUDIO_PERFORMANCE_MODE_LOW_LATENCY,
          "the stream reports the app's rate, channels, format and direction", NULL);
    check(AAudioStream_getFramesPerDataCallback(s) == 256 && AAudioStream_getFramesPerBurst(s) > 0,
          "the stream reports its callback size and a real burst size", NULL);
    check(AAudioStream_getState(s) == AAUDIO_STREAM_STATE_OPEN, "a fresh stream is OPEN", NULL);
    AAudioStreamBuilder_delete(b);

    /* ── 2. start: the callback drives the sink ───────────────────────── */
    rc = AAudioStream_requestStart(s);
    check(rc == AAUDIO_OK && AAudioStream_getState(s) == AAUDIO_STREAM_STATE_STARTED,
          "requestStart puts the stream in STARTED", NULL);
    int32_t next = -1;
    rc = AAudioStream_waitForStateChange(s, AAUDIO_STREAM_STATE_STARTED, &next, 50000000ll);
    check(rc != AAUDIO_OK, "waitForStateChange times out while the state does not change", NULL);

    double peak = 0;
    for (i = 0; i < 400 && st.calls < 10; i++) {
        double rms = mixRms(480);
        if (rms > peak) peak = rms;
        sleepMs(1);
    }
    /* The worker can fill the ring before the first mix, so the callbacks that
     * just finished are still in it: drain a period and take the peak there. */
    for (i = 0; i < 40; i++) {
        double rms = mixRms(480);
        if (rms > peak) peak = rms;
        sleepMs(1);
    }
    check(st.calls >= 10, "the app's data callback runs for every burst", NULL);
    char lvl[64];
    snprintf(lvl, sizeof lvl, "peak RMS %.3f over %d callbacks", peak, st.calls);
    check(peak > 0.05, "the app's own PCM is audible through the mixer", lvl);

    int64_t written = AAudioStream_getFramesWritten(s);
    check(written >= (int64_t)(st.calls - 1) * 256 && written <= (int64_t)st.calls * 256,
          "getFramesWritten counts the frames the sink took", NULL);
    check(AAudioStream_getFramesRead(s) == written, "getFramesRead follows the device clock", NULL);
    AAudioTimestamp ts1, ts2;
    memset(&ts1, 0, sizeof ts1);
    memset(&ts2, 0, sizeof ts2);
    rc = AAudioStream_getTimestamp(s, 1 /* CLOCK_MONOTONIC */, &ts1);
    for (i = 0; i < 60 && st.calls < 14; i++) {
        mixRms(480);
        sleepMs(1);
    }
    aaudio_result_t rc2 = AAudioStream_getTimestamp(s, 1, &ts2);
    check(rc == AAUDIO_OK && rc2 == AAUDIO_OK && ts1.framePosition > 0,
          "getTimestamp answers once audio has gone out", NULL);
    check(ts2.framePosition >= ts1.framePosition && ts2.timeNanoseconds >= ts1.timeNanoseconds,
          "the timestamp advances monotonically", NULL);

    /* ── 3. pause/resume, then stop ───────────────────────────────────── */
    rc = AAudioStream_requestPause(s);
    check(rc == AAUDIO_OK && AAudioStream_getState(s) == AAUDIO_STREAM_STATE_PAUSED,
          "requestPause puts the stream in PAUSED", NULL);
    int callsAtPause = st.calls;
    for (i = 0; i < 40; i++) {
        mixRms(480);
        sleepMs(1);
    }
    check(st.calls <= callsAtPause + 1, "a paused stream stops calling back", NULL);
    rc = AAudioStream_requestStart(s);
    for (i = 0; i < 200 && st.calls < callsAtPause + 3; i++) {
        mixRms(480);
        sleepMs(1);
    }
    check(rc == AAUDIO_OK && st.calls > callsAtPause + 1, "requestStart resumes the callback", NULL);
    rc = AAudioStream_requestStop(s);
    check(rc == AAUDIO_OK && AAudioStream_getState(s) == AAUDIO_STREAM_STATE_STOPPED,
          "requestStop puts the stream in STOPPED", NULL);
    rc = AAudioStream_close(s);
    check(rc == AAUDIO_OK, "close releases the stream", NULL);
    check(apak_wavmixFeedActive() == 0, "closing the stream releases its mixer feed", NULL);

    /* ── 4. the write() path: float32 stereo at 48 kHz, no callback ───── */
    b = NULL;
    s = NULL;
    AAudio_createStreamBuilder(&b);
    AAudioStreamBuilder_setFormat(b, AAUDIO_FORMAT_PCM_FLOAT);
    AAudioStreamBuilder_setSampleRate(b, 48000);
    AAudioStreamBuilder_setChannelCount(b, 2);
    rc = AAudioStreamBuilder_openStream(b, &s);
    check(rc == AAUDIO_OK && AAudioStream_getFormat(s) == AAUDIO_FORMAT_PCM_FLOAT &&
              AAudioStream_getSampleRate(s) == 48000 && AAudioStream_getChannelCount(s) == 2,
          "an app that writes its own PCM gets float32 stereo at 48 kHz", NULL);
    AAudioStreamBuilder_delete(b);
    AAudioStream_requestStart(s);

    float *pcm = (float *)calloc(1024 * 2, sizeof(float));
    for (i = 0; i < 1024; i++) {
        double v = 0.5 * sin(2.0 * 3.14159265358979 * 440.0 * i / 48000.0);
        pcm[i * 2] = (float)v;
        pcm[i * 2 + 1] = (float)v;
    }
    rc = AAudioStream_write(s, pcm, 1024, 20000000ll /* 20 ms */);
    check(rc == 1024, "AAudioStream_write takes every frame", AAudio_convertResultToText(rc));
    check(AAudioStream_getFramesWritten(s) == 1024, "the written frames are the stream's clock", NULL);
    /* SDL2's aaudio driver resolves every entry point at open time, so read has
     * to exist for an output-only stream; asking it for capture is the refusal. */
    rc = AAudioStream_read(s, pcm, 1024, 0);
    check(rc == AAUDIO_ERROR_UNIMPLEMENTED, "a capture read is the documented refusal, not silence",
          AAudio_convertResultToText(rc));
    rc = AAudioStream_read(NULL, pcm, 1024, 0);
    check(rc == AAUDIO_ERROR_INVALID_HANDLE, "read refuses a handle that is not a stream",
          AAudio_convertResultToText(rc));
    double peak2 = 0;
    for (i = 0; i < 8; i++) {
        double rms = mixRms(128);
        if (rms > peak2) peak2 = rms;
    }
    check(peak2 > 0.05, "the app's float32 PCM is audible through the mixer", NULL);
    AAudioStream_requestStop(s);
    AAudioStream_close(s);
    free(pcm);
    check(apak_wavmixFeedActive() == 0, "the write() stream released its feed too", NULL);

    /* ── 5. the refusals: the app lands on something it can hear ──────── */
    b = NULL;
    s = NULL;
    AAudio_createStreamBuilder(&b);
    AAudioStreamBuilder_setSampleRate(b, 96000);
    rc = AAudioStreamBuilder_openStream(b, &s);
    char why[128];
    snprintf(why, sizeof why, "rc %d (%s), stream %s", (int)rc, AAudio_convertResultToText(rc),
             s ? "not NULL" : "NULL");
    check(rc == AAUDIO_ERROR_INVALID_RATE && s == NULL,
          "96 kHz is refused (the board's codec cannot play it)", why);
    AAudioStreamBuilder_setSampleRate(b, 48000);
    AAudioStreamBuilder_setDirection(b, AAUDIO_DIRECTION_INPUT);
    rc = AAudioStreamBuilder_openStream(b, &s);
    check(rc == AAUDIO_ERROR_UNIMPLEMENTED && s == NULL, "capture is refused, not faked",
          AAudio_convertResultToText(rc));
    AAudioStreamBuilder_setDirection(b, AAUDIO_DIRECTION_OUTPUT);
    AAudioStreamBuilder_setFormat(b, AAUDIO_FORMAT_PCM_I32);
    rc = AAudioStreamBuilder_openStream(b, &s);
    check(rc == AAUDIO_ERROR_INVALID_FORMAT && s == NULL, "32-bit PCM is refused, not mangled",
          AAudio_convertResultToText(rc));
    AAudioStreamBuilder_setFormat(b, AAUDIO_FORMAT_PCM_I16);
    AAudioStreamBuilder_setSampleRate(b, 8000);
    AAudioStreamBuilder_setChannelCount(b, 1);
    rc = AAudioStreamBuilder_openStream(b, &s);
    check(rc == AAUDIO_OK && s != NULL && AAudioStream_getSampleRate(s) == 8000,
          "8 kHz mono still opens (the low end of the range)", NULL);
    if (s) AAudioStream_close(s);
    AAudioStreamBuilder_delete(b);

    /* ── 6. close from inside the data callback ───────────────────────── */
    b = NULL;
    s = NULL;
    memset(&st, 0, sizeof st);
    st.rate = 48000;
    st.channels = 2;
    st.closeAfter = 3;
    AAudio_createStreamBuilder(&b);
    AAudioStreamBuilder_setFormat(b, AAUDIO_FORMAT_PCM_I16);
    AAudioStreamBuilder_setSampleRate(b, 48000);
    AAudioStreamBuilder_setChannelCount(b, 2);
    AAudioStreamBuilder_setFramesPerDataCallback(b, 256);
    AAudioStreamBuilder_setDataCallback(b, sineCallback, &st);
    rc = AAudioStreamBuilder_openStream(b, &s);
    check(rc == AAUDIO_OK && s != NULL, "a stream that closes itself opens normally", NULL);
    AAudioStreamBuilder_delete(b);
    AAudioStream_requestStart(s);
    for (i = 0; i < 300 && apak_wavmixFeedActive() > 0; i++) {
        mixRms(480);
        sleepMs(1);
    }
    check(st.calls == 3, "close() from the data callback ends the stream cleanly", NULL);
    check(apak_wavmixFeedActive() == 0, "the self-closing stream's feed is gone", NULL);

    /* ── 7. the text helpers every app logs with ──────────────────────── */
    check(strcmp(AAudio_convertStreamStateToText(AAUDIO_STREAM_STATE_STARTED), "STARTED") == 0,
          "convertStreamStateToText names the states the app waits on", NULL);
    /* Locks the surface an app's own table depends on, by platform literal,
     * not by this test's mirror of the enum. */
    check(strcmp(AAudio_convertResultToText(-880), "AAUDIO_ERROR_INVALID_RATE") == 0 &&
              strcmp(AAudio_convertResultToText(-883), "AAUDIO_ERROR_INVALID_FORMAT") == 0 &&
              strcmp(AAudio_convertResultToText(-892), "AAUDIO_ERROR_INVALID_HANDLE") == 0 &&
              strcmp(AAudio_convertResultToText(-895), "AAUDIO_ERROR_INVALID_STATE") == 0 &&
              strcmp(AAudio_convertResultToText(-898), "AAUDIO_ERROR_ILLEGAL_ARGUMENT") == 0 &&
              strcmp(AAudio_convertResultToText(-882), "AAUDIO_ERROR_OUT_OF_RANGE") == 0,
          "the error codes are the platform's own, which is what an app's oboe table maps",
          AAudio_convertResultToText(-880));
    check(strcmp(AAudio_convertResultToText(AAUDIO_ERROR_INVALID_RATE), "AAUDIO_ERROR_INVALID_RATE") == 0,
          "convertResultToText names the results the app reports", NULL);

    printf(failures ? "FAILURES: %d\n" : "SUCCESS: every AAudio check passed\n", failures);
    return failures ? 1 : 0;
}
