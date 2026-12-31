/* gbaudio_test.c — GameBase's own audio, out of its APK and through the
 * runtime.
 *
 * GameBase is a Bevy (Rust) title: bevy_audio → cpal 0.15 → oboe, which on a
 * firmware without libaaudio.so streams through OpenSL ES. It ships exactly
 * one sound, assets/bounce.wav, decoded by the app itself and pushed as
 * float32 through an Android simple buffer queue. The runtime has to take
 * those bytes three ways and keep one sink:
 *
 *   1. the mixer's PCM entry point (apak_wavmixLoadMemory) decodes the WAV
 *      out of the archive and the mixer plays it — the decode contract every
 *      title's sample uses;
 *   2. AudioTrack.getMinBufferSize answers the probe cpal makes before it
 *      chooses a stream config, so the app lands on 48 kHz stereo float32;
 *   3. an OpenSL ES player created exactly as oboe creates one (locator
 *      SL_DATALOCATOR_ANDROIDSIMPLEBUFFERQUEUE, format PCM_EX float32, the
 *      ANDROIDCONFIGURATION interface) receives the same samples as float32
 *      and they reach the mixer, with the play interface answering position,
 *      state and buffer callbacks from what was really consumed;
 *   4. android.media.MediaPlayer on the same asset reports duration, position
 *      and isPlaying from the decoded track.
 *
 * Every expectation comes from the WAV's own header (22050 Hz, mono, 3969
 * frames, 180 ms) — not from the decoder under test. The mixer's writer
 * thread is disabled by the caller (WAVMIX_NO_THREAD=1) so the test drives
 * the mix itself and nothing depends on wall-clock pacing.
 *
 * PASS means every assertion held; any mismatch prints and fails the run.
 */

#include <math.h>
#include <stdint.h>
#include <time.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h" /* ANDROIDRT_EXPORT: the shim's sl* entry points */
#include "apkzip.h"
#include "jni.h"
#include "wavmix.h"

/* The runner owns these; this probe exercises audio only. */
void runner_requestExit(ActivityRunner *runner, int code) {
    (void)runner;
    (void)code;
}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

/* ── the OpenSL ES client surface, embedded as oboe embeds it ───────── */

typedef uint32_t SLuint32;
typedef int32_t  SLint32;
typedef int16_t  SLint16;
typedef char     SLchar;
typedef SLuint32 SLboolean;
typedef SLuint32 SLresult;
typedef SLuint32 SLmillisecond;

#define SL_RESULT_SUCCESS             0x00000000
#define SL_RESULT_PARAMETER_INVALID   0x00000002
#define SL_RESULT_FEATURE_UNSUPPORTED 0x0000000C

#define SL_FALSE 0u
#define SL_TRUE  1u

#define SL_PLAYSTATE_STOPPED 1
#define SL_PLAYSTATE_PLAYING 3

#define SL_DATALOCATOR_ANDROIDSIMPLEBUFFERQUEUE 0x800007BDu
#define SL_DATALOCATOR_OUTPUTMIX               0x00000004u
#define SL_ANDROID_DATAFORMAT_PCM_EX           0x00000004u
#define SL_ANDROID_PCM_REPRESENTATION_FLOAT    0x00000003u
#define SL_BYTEORDER_LITTLEENDIAN              0x00000002u
#define SL_SPEAKER_FRONT_LEFT                  0x00000001u
#define SL_SPEAKER_FRONT_RIGHT                 0x00000002u

struct SLInterfaceID_ {
    uint32_t time_low;
    uint16_t time_mid;
    uint16_t time_hi_and_version;
    uint16_t clock_seq;
    uint8_t  node[6];
};
typedef const struct SLInterfaceID_ *SLInterfaceID;

/* Bytes quoted from wilhelm libopensles/OpenSLES_IID.c, the values oboe's
 * header carries — identical to the shim's own constants. */
static const struct SLInterfaceID_ SL_IID_ENGINE = {
    0x8d97c260, 0xddd4, 0x11db, 0x958f, { 0x00, 0x02, 0xa5, 0xd5, 0xc5, 0x1b } };
static const struct SLInterfaceID_ SL_IID_PLAY = {
    0xef0bd9c0, 0xddd7, 0x11db, 0xbf49, { 0x00, 0x02, 0xa5, 0xd5, 0xc5, 0x1b } };
static const struct SLInterfaceID_ SL_IID_ANDROIDSIMPLEBUFFERQUEUE = {
    0x198e4940, 0xc5d7, 0x11df, 0xa2a6, { 0x00, 0x02, 0xa5, 0xd5, 0xc5, 0x1b } };
static const struct SLInterfaceID_ SL_IID_ANDROIDCONFIGURATION = {
    0x89f6a7e0, 0xbeac, 0x11df, 0x8b5c, { 0x00, 0x02, 0xa5, 0xd5, 0xc5, 0x1b } };

typedef void *SLObjectItf;

struct SLDataSource_ { void *pLocator; void *pFormat; };
struct SLDataSink_   { void *pLocator; void *pFormat; };

struct SLObjectVt {
    SLresult (*Realize)(void *self, SLboolean async);
    SLresult (*Resume)(void *self, SLboolean async);
    SLresult (*GetState)(void *self, SLuint32 *pState);
    SLresult (*GetInterface)(void *self, SLInterfaceID iid, void **pItf);
    SLresult (*RegisterCallback)(void *self, void *cb, void *ctx);
    void     (*AbortAsyncOperation)(void *self);
    void     (*Destroy)(void *self);
};
struct SLEngineVt {
    SLresult (*pad0)(void); SLresult (*pad1)(void);
    SLresult (*CreateAudioPlayer)(void *self, SLObjectItf *pPlayer,
                                  const struct SLDataSource_ *pSrc,
                                  const struct SLDataSink_ *pSnk,
                                  SLuint32 numIfs, const SLInterfaceID *iids,
                                  const SLboolean *required);
    SLresult (*pad3)(void); SLresult (*pad4)(void);
    SLresult (*pad5)(void); SLresult (*pad6)(void);
    SLresult (*CreateOutputMix)(void *self, SLObjectItf *pMix,
                                SLuint32 numIfs, const SLInterfaceID *iids,
                                const SLboolean *required);
};
struct SLPlayVt {
    SLresult (*SetPlayState)(void *self, SLuint32 state);
    SLresult (*GetPlayState)(void *self, SLuint32 *pState);
    SLresult (*GetDuration)(void *self, SLmillisecond *pMsec);
    SLresult (*GetPosition)(void *self, SLmillisecond *pMsec);
};
struct SLBufferQueueVt {
    SLresult (*Enqueue)(void *self, const void *pBuffer, SLuint32 size);
    SLresult (*Clear)(void *self);
    SLresult (*GetState)(void *self, void *pState);
    SLresult (*RegisterCallback)(void *self,
                                 void (*callback)(void *caller, void *pContext),
                                 void *pContext);
};
struct SLAndroidConfigVt {
    SLresult (*SetConfiguration)(void *self, const SLchar *key,
                                 const void *value, SLuint32 size);
};

struct SLDataLocator_AndroidSimpleBufferQueue { SLuint32 locatorType; SLuint32 numBuffers; };
struct SLDataLocator_OutputMix { SLuint32 locatorType; void *outputMix; };
struct SLDataFormat_PCM_EX {
    SLuint32 formatType;
    SLuint32 numChannels;
    SLuint32 samplesPerSec; /* milliHertz */
    SLuint32 bitsPerSample;
    SLuint32 containerSize;
    SLuint32 channelMask;
    SLuint32 endianness;
    SLuint32 representation;
};

extern ANDROIDRT_EXPORT SLresult
slCreateEngine(void **engineObjectOut, uint32_t numOptions, const void *engineOptions,
               uint32_t numInterfaces, const SLInterfaceID *interfaceIds,
               const SLboolean *interfaceRequired);

/* ── JNIEnv table slots an app's cpal/oboe probe uses (JNI 1.6 order) ── */

enum {
    S_FindClass = 6,
    S_NewObject = 28,
    S_GetMethodID = 33,
    S_GetStaticMethodID = 113,
    S_CallStaticIntMethod = 129,
};

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnGetMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnNewObject)(void *env, void *clazz, void *mid, ...);
typedef void *(*FnGetStaticMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef int32_t (*FnCallStaticIntMethod)(void *env, void *clazz, void *mid, ...);

static void *g_env;
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

/* ── probe plumbing ─────────────────────────────────────────────────── */

static int failures;

static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

static uint16_t rd16(const unsigned char *p) {
    return (uint16_t)((uint16_t)p[0] | (uint16_t)p[1] << 8);
}
static uint32_t rd32(const unsigned char *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}

/* The WAV's own facts: everything the assertions compare against comes from
 * these header fields, never from the decoder under test. */
struct WavFacts {
    int rate, channels, bits;
    long frames;      /* data bytes / block align */
    long ms;
    const unsigned char *pcm;
};

static int parseWav(const unsigned char *b, size_t len, struct WavFacts *f) {
    size_t off;
    int haveFmt = 0;
    if (len < 44 || memcmp(b, "RIFF", 4) != 0 || memcmp(b + 8, "WAVE", 4) != 0) return 0;
    memset(f, 0, sizeof *f);
    off = 12;
    while (off + 8 <= len) {
        const unsigned char *id = b + off;
        uint32_t size = rd32(b + off + 4);
        if (memcmp(id, "fmt ", 4) == 0 && size >= 16 && off + 24 <= len) {
            f->channels = rd16(b + off + 10);
            f->rate = (int)rd32(b + off + 12);
            f->bits = rd16(b + off + 22);
            haveFmt = 1;
        } else if (memcmp(id, "data", 4) == 0) {
            size_t avail = len - (off + 8);
            size_t bytes = size < avail ? size : avail;
            int align = f->channels * (f->bits / 8);
            f->pcm = b + off + 8;
            f->frames = align > 0 ? (long)(bytes / (size_t)align) : 0;
            f->ms = f->rate > 0 ? f->frames * 1000 / f->rate : 0;
            if (haveFmt) return 1;
        }
        off += 8 + (size_t)size + (size & 1u);
    }
    return 0;
}

/* Mix `frames` frames and return their RMS (the caller's own drive of the
 * mixer; the writer thread is off so this is deterministic). */
static double mixSpan(long frames, int *lastVoices) {
    static int16_t buf[1024 * APAK_WAVMIX_CHANNELS];
    double sum = 0.0;
    long done = 0;
    if (lastVoices) *lastVoices = 0;
    while (done < frames) {
        long n = frames - done < 1024 ? frames - done : 1024;
        int v = apak_wavmixMix(buf, (int)n);
        long i;
        if (lastVoices) *lastVoices = v;
        for (i = 0; i < n * APAK_WAVMIX_CHANNELS; i++) sum += (double)buf[i] * (double)buf[i];
        done += n;
    }
    return frames > 0 ? sqrt(sum / (double)(frames * APAK_WAVMIX_CHANNELS)) : 0.0;
}

static long mixUntilPosition(struct SLPlayVt *playVt, void *playItf, long wantFrames,
                             long srcFrames48, double *rms) {
    static int16_t buf[1024 * APAK_WAVMIX_CHANNELS];
    double sum = 0.0;
    long counted = 0, mixed = 0;
    while (mixed < srcFrames48 * 4) {
        int v = apak_wavmixMix(buf, 1024);
        long i;
        (void)v;
        for (i = 0; i < 1024 * APAK_WAVMIX_CHANNELS && counted < wantFrames * APAK_WAVMIX_CHANNELS; i++) {
            sum += (double)buf[i] * (double)buf[i];
            counted++;
        }
        mixed += 1024;
        {
            SLmillisecond p = 0;
            playVt->GetPosition(playItf, &p);
            if (mixed >= wantFrames && (long)p * APAK_WAVMIX_RATE / 1000 >= wantFrames - 1024) break;
        }
    }
    *rms = counted > 0 ? sqrt(sum / (double)counted) : 0.0;
    return mixed;
}

/* ── the OpenSL ES side: exactly the shape oboe creates ─────────────── */

static int g_cbCount;
static void bqCallback(void *caller, void *ctx) {
    (void)caller;
    (void)ctx;
    g_cbCount++;
}

static void zsleep(int ms) {
    struct timespec ts;
    ts.tv_sec = ms / 1000;
    ts.tv_nsec = (long)(ms % 1000) * 1000000L;
    nanosleep(&ts, NULL);
}

static double nowMs(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1e6;
}

int main(int argc, char **argv) {
    const char *apk = argc > 1 ? argv[1] : "gamebase.apk";
    const char *root = getenv("GBAUDIO_ROOT");
    ApakZip *z;
    const ApakZipEntry *entry;
    unsigned char *wavBytes;
    size_t wavLen = 0;
    char err[256] = "";
    struct WavFacts facts;
    long expected48;
    double rms;

    setvbuf(stdout, NULL, _IONBF, 0);
    if (!root || !*root) root = ".";

    z = apak_zipOpen(apk, err, sizeof err);
    check(z != NULL, "GameBase's APK opens as an archive", err);
    if (!z) return 1;

    entry = apak_zipFind(z, "assets/bounce.wav");
    check(entry != NULL, "it ships assets/bounce.wav", NULL);
    if (!entry) {
        apak_zipClose(z);
        return 1;
    }
    wavBytes = (unsigned char *)apak_zipReadAll(z, entry, 4u * 1024u * 1024u, &wavLen, err, sizeof err);
    check(wavBytes != NULL && wavLen > 44, "the asset's bytes come out of the archive", err);
    if (!wavBytes) {
        apak_zipClose(z);
        return 1;
    }
    check(parseWav(wavBytes, wavLen, &facts), "its RIFF header parses", NULL);
    printf("  assets/bounce.wav: %ld bytes, %d Hz, %d ch, %d-bit, %ld frames (%ld ms)\n",
           (long)wavLen, facts.rate, facts.channels, facts.bits, facts.frames, facts.ms);
    check(facts.rate == 22050 && facts.channels == 1 && facts.bits == 16,
          "the header says 22050 Hz mono 16-bit (the title's own asset)", NULL);
    expected48 = (long)((long long)facts.frames * APAK_WAVMIX_RATE / (facts.rate > 0 ? facts.rate : 1));

    /* ── 1. the mixer's decode entry point, on the title's own bytes ─── */
    {
        int sample = apak_wavmixLoadMemory(wavBytes, wavLen);
        int stream;
        int voices = 0;
        check(sample > 0, "the mixer decodes bounce.wav through its PCM entry point", NULL);
        if (sample > 0) {
            int frames = apak_wavmixSampleFrames(sample);
            char detail[160];
            snprintf(detail, sizeof detail, "decoded %d frames, header implies %ld at 48 kHz",
                     frames, expected48);
            check(frames > 0 && labs((long)frames - expected48) <= 2,
                  "the decoded length is the header's own 180 ms", detail);
            stream = apak_wavmixPlay(sample, 1.0f, 1.0f, 0, 1.0f);
            check(stream > 0, "the sample starts a voice on the mixer", NULL);
            {
                double half, rest, midPos;
                /* Half the track: the voice's own clock must be there. */
                half = mixSpan(expected48 / 2, &voices);
                midPos = apak_wavmixStreamPosition(stream);
                rest = mixSpan(expected48 - expected48 / 2 + 64, NULL);
                rms = sqrt((half * half + rest * rest) / 2.0);
                printf("  the voice's own clock at the halfway point: %.0f of %ld frames\n",
                       midPos, (long)(expected48 / 2));
                check(midPos >= (double)(expected48 / 2) * 0.98 &&
                          midPos <= (double)(expected48 / 2) + 64.0,
                      "its position advances with the audio it mixed", NULL);
            }
            printf("  decoded PCM RMS over %ld frames: %.0f (%s sink)\n", expected48, rms,
                   apak_wavmixSink());
            check(rms > 300.0, "the decoded PCM is audible (nonzero RMS)", NULL);
            check(apak_wavmixStreamPlaying(stream) == 0, "the sample plays to its end", NULL);
            apak_wavmixUnload(sample);
        }
    }

    /* ── 2. what the app's audio backend asks Java before it opens ───── */
    {
        static ApakJniConfig cfg;
        static char rootBuf[512], filesBuf[512], externalBuf[512], obbBuf[512], cacheBuf[512];
        snprintf(rootBuf, sizeof rootBuf, "%s", root);
        snprintf(filesBuf, sizeof filesBuf, "%s/files", root);
        snprintf(externalBuf, sizeof externalBuf, "%s/external", root);
        snprintf(obbBuf, sizeof obbBuf, "%s/obb", root);
        snprintf(cacheBuf, sizeof cacheBuf, "%s/cache", root);
        cfg.dataRoot = rootBuf;
        cfg.filesDir = filesBuf;
        cfg.externalDir = externalBuf;
        cfg.obbDir = obbBuf;
        cfg.cacheDir = cacheBuf;
        cfg.packageName = "com.bevy.gamebase";
        cfg.activityClass = "android.app.NativeActivity";
        cfg.versionName = "1.0";
        cfg.apkPath = apk;
        cfg.stagedRoot = ".";
        cfg.libDir = "lib/arm64-v8a";
        cfg.model = "Smart Pro";
        cfg.board = "tg5040";
        cfg.panelW = 1280;
        cfg.panelH = 720;
        cfg.dpi = 200.0f;
        cfg.sdkVersion = 28;
        apak_jniInit(&cfg);
        g_env = apak_jniMainEnv();
        check(g_env != NULL, "the JNI environment starts", NULL);
    }

    if (g_env) {
        void *cls = FN(S_FindClass, FnFindClass)(g_env, "android/media/AudioTrack");
        void *mid = cls ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(
                              g_env, cls, "getMinBufferSize", "(III)I")
                        : NULL;
        int hi, ok48, okMono = 0;
        check(cls != NULL && mid != NULL, "AudioTrack.getMinBufferSize is implemented", NULL);
        hi = mid ? FN(S_CallStaticIntMethod, FnCallStaticIntMethod)(g_env, cls, mid, 96000, 12, 4) : 0;
        ok48 = mid ? FN(S_CallStaticIntMethod, FnCallStaticIntMethod)(g_env, cls, mid, 48000, 12, 4) : 0;
        okMono = mid ? FN(S_CallStaticIntMethod, FnCallStaticIntMethod)(g_env, cls, mid, 48000, 4, 2) : 0;
        printf("  getMinBufferSize: 96000/stereo/float=%d, 48000/stereo/float=%d, "
               "48000/mono/16-bit=%d\n", hi, ok48, okMono);
        check(hi == -2, "96 kHz is refused (the board's codec cannot play it)", NULL);
        check(ok48 > 0, "48 kHz stereo float32 answers — the config cpal lands on", NULL);
        check(okMono > 0, "48 kHz mono 16-bit answers too", NULL);
    }

    /* ── 3. the sink the app actually calls: an oboe-shaped SL player ── */
    {
        SLObjectItf engine = NULL, mix = NULL, player = NULL;
        void *eitf = NULL, *mixItf = NULL, *playItf = NULL, *bqItf = NULL, *cfgItf = NULL;
        struct SLEngineVt *engVt;
        struct SLPlayVt *playVt;
        struct SLBufferQueueVt *bqVt;
        struct SLAndroidConfigVt *cfgVt;
        struct SLDataLocator_AndroidSimpleBufferQueue srcLoc = {
            SL_DATALOCATOR_ANDROIDSIMPLEBUFFERQUEUE, 4 };
        struct SLDataFormat_PCM_EX fmt = {
            SL_ANDROID_DATAFORMAT_PCM_EX, 2, APAK_WAVMIX_RATE * 1000,
            32, 32, SL_SPEAKER_FRONT_LEFT | SL_SPEAKER_FRONT_RIGHT,
            SL_BYTEORDER_LITTLEENDIAN, SL_ANDROID_PCM_REPRESENTATION_FLOAT };
        struct SLDataLocator_OutputMix snkLoc = { SL_DATALOCATOR_OUTPUTMIX, NULL };
        struct SLDataSource_ src = { &srcLoc, &fmt };
        struct SLDataSink_ snk = { &snkLoc, NULL };
        static const SLInterfaceID playerIfs[] = {
            &SL_IID_PLAY, &SL_IID_ANDROIDSIMPLEBUFFERQUEUE, &SL_IID_ANDROIDCONFIGURATION };
        static const SLboolean wanted[] = { SL_TRUE, SL_TRUE, SL_TRUE };
        static float pcm[APAK_WAVMIX_RATE * 2 * APAK_WAVMIX_CHANNELS]; /* up to 2 s */
        long i, made = 0, chunk = 1024;
        int nChunks = 0;
        SLuint32 streamType = 3; /* AUDIO_STREAM_MUSIC */
        SLmillisecond pos = 0;
        SLuint32 pstate = 0;

        check(slCreateEngine((void **)&engine, 0, NULL, 0, NULL, NULL) == SL_RESULT_SUCCESS &&
                  engine != NULL,
              "slCreateEngine returns a handle", NULL);
        check((*(struct SLObjectVt **)engine)->Realize(engine, SL_FALSE) == SL_RESULT_SUCCESS,
              "engine Realizes", NULL);
        check((*(struct SLObjectVt **)engine)->GetInterface(engine, &SL_IID_ENGINE, &eitf) ==
                  SL_RESULT_SUCCESS,
              "engine routes SL_IID_ENGINE", NULL);
        engVt = *(struct SLEngineVt **)eitf;

        check(engVt->CreateOutputMix(eitf, &mix, 0, NULL, NULL) == SL_RESULT_SUCCESS &&
                  (*(struct SLObjectVt **)mix)->Realize(mix, SL_FALSE) == SL_RESULT_SUCCESS,
              "CreateOutputMix succeeds", NULL);
        snkLoc.outputMix = mix;
        (void)mixItf;

        check(engVt->CreateAudioPlayer(eitf, &player, &src, &snk, 3, playerIfs, wanted) ==
                  SL_RESULT_SUCCESS &&
                  player != NULL,
              "CreateAudioPlayer takes Android's buffer queue + PCM_EX float32", NULL);
        if (player) {
            check((*(struct SLObjectVt **)player)->Realize(player, SL_FALSE) == SL_RESULT_SUCCESS,
                  "the player Realizes", NULL);
            check((*(struct SLObjectVt **)player)->GetInterface(player, &SL_IID_PLAY, &playItf) ==
                      SL_RESULT_SUCCESS,
                  "it routes SL_IID_PLAY", NULL);
            check((*(struct SLObjectVt **)player)->GetInterface(
                      player, &SL_IID_ANDROIDSIMPLEBUFFERQUEUE, &bqItf) == SL_RESULT_SUCCESS,
                  "it routes SL_IID_ANDROIDSIMPLEBUFFERQUEUE", NULL);
            check((*(struct SLObjectVt **)player)->GetInterface(
                      player, &SL_IID_ANDROIDCONFIGURATION, &cfgItf) == SL_RESULT_SUCCESS,
                  "it routes SL_IID_ANDROIDCONFIGURATION", NULL);
        }
        if (playItf && bqItf && cfgItf) {
            playVt = *(struct SLPlayVt **)playItf;
            bqVt = *(struct SLBufferQueueVt **)bqItf;
            cfgVt = *(struct SLAndroidConfigVt **)cfgItf;

            check(cfgVt->SetConfiguration(cfgItf, "androidStreamType", &streamType,
                                          (SLuint32)sizeof streamType) == SL_RESULT_SUCCESS,
                  "SetConfiguration accepts the app's stream type", NULL);
            check(bqVt->RegisterCallback(bqItf, bqCallback, NULL) == SL_RESULT_SUCCESS,
                  "the buffer-queue callback registers", NULL);

            /* The app's own samples, resampled to the stream it asked for and
             * handed over as float32 — what rodio gives cpal every block. */
            if (expected48 * 2 > (long)(sizeof pcm / sizeof pcm[0])) {
                check(0, "the asset fits the probe's float buffer", NULL);
                expected48 = (long)(sizeof pcm / sizeof pcm[0]) / 2;
            }
            for (i = 0; i < expected48; i++) {
                double posf = (double)i * (double)facts.rate / (double)APAK_WAVMIX_RATE;
                long i0 = (long)posf;
                long i1;
                double frac, a, b, v;
                if (i0 >= facts.frames) i0 = facts.frames - 1;
                i1 = i0 + 1 < facts.frames ? i0 + 1 : i0;
                frac = posf - (double)i0;
                a = (double)(int16_t)rd16(facts.pcm + i0 * 2);
                b = (double)(int16_t)rd16(facts.pcm + i1 * 2);
                v = (a + (b - a) * frac) / 32768.0;
                pcm[2 * i] = (float)v;
                pcm[2 * i + 1] = (float)v;
            }

            while (made < expected48) {
                long n = expected48 - made < chunk ? expected48 - made : chunk;
                check(bqVt->Enqueue(bqItf, pcm + made * 2, (SLuint32)(n * 2 * 4)) ==
                          SL_RESULT_SUCCESS,
                      nChunks == 0 ? "Enqueue takes the title's float32 PCM" : "Enqueue continues",
                      NULL);
                made += n;
                nChunks++;
            }
            check(playVt->SetPlayState(playItf, SL_PLAYSTATE_PLAYING) == SL_RESULT_SUCCESS,
                  "SetPlayState(PLAYING)", NULL);

            /* Nothing pulls the feed until this thread mixes, so the player's
             * first 64 msof the track is already sitting in the ring: let it
             * get there before measuring, so the RMS is the audio itself and
             * not whatever lead-in was still unwritten. */
            zsleep(100);
            mixUntilPosition(playVt, playItf, expected48, expected48, &rms);
            {
                /* Keep pulling until the player has handed the mixer every
                 * frame of the track (the ring holds only 64 ms), bounded. */
                double t0 = nowMs();
                long guard = 0;
                pos = 0;
                while (nowMs() - t0 < 3000.0 && guard < expected48 * 8) {
                    int16_t pad[1024 * APAK_WAVMIX_CHANNELS];
                    apak_wavmixMix(pad, 512);
                    guard += 512;
                    playVt->GetPosition(playItf, &pos);
                    if ((long)pos >= facts.ms && g_cbCount >= nChunks) break;
                    zsleep(2);
                }
            }
            printf("  the app's float32 PCM through the mixer: RMS %.0f over %ld frames\n",
                   rms, expected48);
            check(rms > 300.0, "the app's own audio reaches the mixer and is audible", NULL);
            check(g_cbCount == nChunks, "every enqueued buffer completed and called back", NULL);

            check(playVt->GetPlayState(playItf, &pstate) == SL_RESULT_SUCCESS &&
                      pstate == SL_PLAYSTATE_PLAYING,
                  "GetPlayState reports PLAYING", NULL);
            check(playVt->GetPosition(playItf, &pos) == SL_RESULT_SUCCESS &&
                      pos + 20 >= (SLmillisecond)facts.ms && pos <= (SLmillisecond)facts.ms + 200,
                  "GetPosition reaches the track's own 180 ms", NULL);
            printf("  play position after the mix: %u ms (header says %ld ms)\n",
                   (unsigned)pos, facts.ms);

            check(playVt->SetPlayState(playItf, SL_PLAYSTATE_STOPPED) == SL_RESULT_SUCCESS,
                  "the player stops", NULL);
            (*(struct SLObjectVt **)player)->Destroy(player);
            player = NULL;
        }
        if (mix) (*(struct SLObjectVt **)mix)->Destroy(mix);
        if (engine) (*(struct SLObjectVt **)engine)->Destroy(engine);
        {
            double t0 = nowMs();
            while (apak_wavmixFeedActive() != 0 && nowMs() - t0 < 3000.0) zsleep(5);
        }
        check(apak_wavmixFeedActive() == 0, "the player's mixer feed is released with it", NULL);
    }

    /* ── 4. MediaPlayer on the same asset: duration, position, isPlaying ─ */
    if (g_env) {
        void *cls;
        fprintf(stderr, "[gbaudio] phase 4: MediaPlayer\n");
        cls = FN(S_FindClass, FnFindClass)(g_env, "android/media/MediaPlayer");
        void *mid = cls ? FN(S_GetMethodID, FnGetMethodID)(g_env, cls, "<init>", "()V") : NULL;
        void *player = mid ? FN(S_NewObject, FnNewObject)(g_env, cls, mid) : NULL;
        ApakJValue args[2], ret;
        int duration = -1, position = -1, playing = 0;

        check(player != NULL, "a MediaPlayer the app can hold", NULL);
        if (player) {
            memset(args, 0, sizeof args);
            args[0].l = apak_jniNewString("assets/bounce.wav");
            check(apak_jniCallMethod(g_env, (ApakJObject *)player, "setDataSource",
                                     "(Ljava/lang/String;)V", args, NULL) == 0,
                  "setDataSource() takes the asset's path inside the APK", NULL);
            check(apak_jniCallMethod(g_env, (ApakJObject *)player, "prepare", "()V", NULL, NULL) == 0,
                  "prepare() decodes it (read out of the archive)", NULL);
            memset(&ret, 0, sizeof ret);
            if (apak_jniCallMethod(g_env, (ApakJObject *)player, "getDuration", "()I", NULL,
                                   &ret) == 0)
                duration = ret.i;
            printf("  MediaPlayer reports %d ms for the asset the header calls %ld ms\n",
                   duration, facts.ms);
            check(duration > 0 && labs((long)duration - facts.ms) <= 30,
                  "getDuration() is the file's own length", NULL);
            check(apak_jniCallMethod(g_env, (ApakJObject *)player, "start", "()V", NULL, NULL) == 0,
                  "start() plays it", NULL);
            memset(&ret, 0, sizeof ret);
            if (apak_jniCallMethod(g_env, (ApakJObject *)player, "isPlaying", "()Z", NULL,
                                   &ret) == 0)
                playing = ret.z;
            check(playing == 1, "isPlaying() is true while it sounds", NULL);
            rms = mixSpan(expected48 / 2, NULL); /* 90 ms of it */
            memset(&ret, 0, sizeof ret);
            if (apak_jniCallMethod(g_env, (ApakJObject *)player, "getCurrentPosition", "()I", NULL,
                                   &ret) == 0)
                position = ret.i;
            printf("  after mixing 90 ms: getCurrentPosition() = %d ms, RMS %.0f\n", position, rms);
            check(position >= 60, "getCurrentPosition() follows the audio it mixed", NULL);
            check(rms > 300.0, "its audio reaches the sink as audible PCM", NULL);
            apak_jniCallMethod(g_env, (ApakJObject *)player, "release", "()V", NULL, NULL);
        }
        apak_jniReport();
    }

    free(wavBytes);
    apak_zipClose(z);
    printf("\n%s: %d check(s) failed\n", failures ? "FAILED" : "SUCCESS", failures);
    return failures ? 1 : 0;
}
