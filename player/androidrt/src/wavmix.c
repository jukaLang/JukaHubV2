/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* wavmix.c — decode a title's samples and mix them for SoundPool/MediaPlayer.
 *
 * See wavmix.h for what this is and why. The short version: SoundPool's
 * effects are WAV and its music is Ogg Vorbis or MP3 (the three decoders:
 * RIFF/WAVE here, stb_vorbis in oggvorbis.c, dr_mp3 in mp3dec.c), so those
 * decoders plus a voice mixer are all that stands between a title's audio
 * calls and real sound on the handheld. The
 * output is ALSA's "default" device through dlopen("libasound.so.2") — the
 * same device the OpenSL ES engine writes to — and without ALSA the mixer
 * paces silently at the right rate, so behaviour is identical on a host.
 */
#define _GNU_SOURCE
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "dlport.h"
#include "mp3dec.h"
#include "oggvorbis.h"
#include "wavmix.h"

#define WAVMIX_TAG "[androidrt][audio] wavmix: "
/* One period of the writer thread: 1024 frames is ~21 ms at 48 kHz. */
#define WAVMIX_PERIOD 1024

typedef struct {
    int16_t *pcm; /* 48 kHz, stereo, interleaved */
    int frames;
    int used;
} WavSample;

typedef struct {
    int sample;    /* index into g_samples, -1 when the voice is free */
    double pos;    /* frame position in the sample */
    double step;   /* rate: 1.0 plays at the file's own speed */
    float left, right;
    int loop;      /* 0 once, -1 forever, n > 0 n more times */
    int paused;
    int used;
} WavVoice;

static WavSample g_samples[APAK_WAVMIX_MAX_SAMPLES];
static WavVoice g_voices[APAK_WAVMIX_MAX_VOICES];
static pthread_mutex_t g_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_t g_writer;
static int g_writerStarted;
static int32_t *g_acc; /* mixing accumulator, grown as needed */
static int g_accFrames;

/* ── dynamic ALSA, the same calls openslessim.c makes ────────────────── */

typedef struct {
    void *lib;
    int (*pcmOpen)(void **, const char *, int, int, void **);
    int (*pcmSetParams)(void *, int, int, unsigned, unsigned, int, unsigned);
    int (*pcmClose)(void *);
    long (*pcmWritei)(void *, const void *, unsigned long);
} WavAlsa;

static WavAlsa g_alsa;
static int g_alsaTried;

static void *wavmixWriter(void *arg);
static void ensureWriter(void);

/* WAVMIX_NO_THREAD=1 keeps the writer from starting, so a test owns the clock:
 * it calls apak_wavmixMix itself and sees exactly the frames it asked for.
 * Nothing else uses it. */
static int writerDisabled(void) {
    const char *v = getenv("WAVMIX_NO_THREAD");
    return v && *v && strcmp(v, "0") != 0;
}

static long long nowNs(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (long long)t.tv_sec * 1000000000LL + t.tv_nsec;
}

#define ALSA_STREAM_PLAYBACK   0
#define ALSA_PCM_FORMAT_S16_LE 2
#define ALSA_RW_INTERLEAVED    3
#define ALSA_LATENCY_US        200000

static void alsaInit(void) {
    if (g_alsaTried) return;
    g_alsaTried = 1;
    memset(&g_alsa, 0, sizeof g_alsa);
    g_alsa.lib = rt_dlopen("libasound.so.2", 0);
    if (!g_alsa.lib) {
        fprintf(stderr, WAVMIX_TAG "no libasound.so.2 (%s) — SoundPool effects mix but pace silently\n",
                rt_dlerror());
        return;
    }
    g_alsa.pcmOpen = (int (*)(void **, const char *, int, int, void **))rt_dlsym(g_alsa.lib, "snd_pcm_open");
    g_alsa.pcmSetParams = (int (*)(void *, int, int, unsigned, unsigned, int, unsigned))rt_dlsym(
        g_alsa.lib, "snd_pcm_set_params");
    g_alsa.pcmClose = (int (*)(void *))rt_dlsym(g_alsa.lib, "snd_pcm_close");
    g_alsa.pcmWritei = (long (*)(void *, const void *, unsigned long))rt_dlsym(g_alsa.lib, "snd_pcm_writei");
    if (!g_alsa.pcmOpen || !g_alsa.pcmSetParams || !g_alsa.pcmClose || !g_alsa.pcmWritei) {
        fprintf(stderr, WAVMIX_TAG "libasound.so.2 lacks the PCM calls — silent pacing\n");
        rt_dlclose(g_alsa.lib);
        memset(&g_alsa, 0, sizeof g_alsa);
    } else {
        fprintf(stderr, WAVMIX_TAG "ALSA ready for SoundPool effects (48 kHz stereo)\n");
    }
}

const char *apak_wavmixSink(void) {
    if (!g_alsaTried) alsaInit();
    return g_alsa.lib ? "alsa" : "silent";
}

/* ── RIFF/WAVE → the mixer's own format ──────────────────────────────── */

static uint32_t le32(const unsigned char *p) {
    return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}
static uint16_t le16(const unsigned char *p) { return (uint16_t)((uint32_t)p[0] | (uint32_t)p[1] << 8); }

/* sampleAt reads one channel of one source frame as signed 16-bit. */
static float sampleAt(const unsigned char *data, long frame, int channel, int bits, int channels) {
    const unsigned char *p = data + (size_t)frame * (size_t)channels * (size_t)(bits / 8) +
                             (size_t)channel * (size_t)(bits / 8);
    if (bits == 8) return ((float)((int)p[0] - 128)) * 256.0f; /* unsigned → signed */
    return (float)(int16_t)le16(p);                            /* 16-bit little-endian */
}

/* decodeWav converts one RIFF/WAVE buffer. Returns 0 for anything this
 * decoder does not read (not a WAV, compressed, more than two channels). */
static int decodeWav(const unsigned char *d, size_t len, int16_t **out, int *outFrames) {
    size_t pos = 12;
    const unsigned char *data = NULL;
    size_t dataLen = 0;
    uint32_t rate = 0;
    int format = 1, channels = 0, bits = 0;
    long srcFrames, frames, f;
    int16_t *pcm;

    if (len < 44 || memcmp(d, "RIFF", 4) != 0 || memcmp(d + 8, "WAVE", 4) != 0) return 0;
    while (pos + 8 <= len) {
        uint32_t size = le32(d + pos + 4);
        size_t body = pos + 8;
        if (size > len - body) size = (uint32_t)(len - body); /* tolerate a cut-off last chunk */
        if (memcmp(d + pos, "fmt ", 4) == 0 && size >= 16) {
            format = le16(d + body);
            channels = le16(d + body + 2);
            rate = le32(d + body + 4);
            bits = le16(d + body + 14);
        } else if (memcmp(d + pos, "data", 4) == 0 && !data) {
            data = d + body;
            dataLen = size;
        }
        pos = body + size + (size & 1); /* chunks are word-aligned */
    }
    /* 1 is PCM; 0xfffe is WAVE_FORMAT_EXTENSIBLE, whose sub-format for the
     * files a game ships is PCM too. */
    if (!data || channels < 1 || channels > 2 || (bits != 8 && bits != 16) || (format != 1 && format != 0xfffe))
        return 0;
    if (!rate) rate = APAK_WAVMIX_RATE;
    srcFrames = (long)(dataLen / ((size_t)channels * (size_t)(bits / 8)));
    if (srcFrames <= 0) return 0;
    frames = (long)((double)srcFrames * APAK_WAVMIX_RATE / (double)rate) + 1;
    if (frames > APAK_WAVMIX_MAX_FRAMES) frames = APAK_WAVMIX_MAX_FRAMES;
    pcm = malloc(sizeof(int16_t) * APAK_WAVMIX_CHANNELS * (size_t)frames);
    if (!pcm) return 0;
    for (f = 0; f < frames; f++) {
        double src = (double)f * (double)rate / (double)APAK_WAVMIX_RATE;
        long i0 = (long)src;
        int c;
        double frac;
        if (i0 >= srcFrames) i0 = srcFrames - 1;
        if (i0 < 0) i0 = 0;
        frac = src - (double)i0;
        for (c = 0; c < APAK_WAVMIX_CHANNELS; c++) {
            int sc = channels == 1 ? 0 : c;
            long i1 = i0 + 1 < srcFrames ? i0 + 1 : i0;
            float v0 = sampleAt(data, i0, sc, bits, channels);
            float v1 = sampleAt(data, i1, sc, bits, channels);
            float v = v0 + (v1 - v0) * (float)frac;
            if (v > 32767.0f) v = 32767.0f;
            if (v < -32768.0f) v = -32768.0f;
            pcm[(size_t)f * APAK_WAVMIX_CHANNELS + (size_t)c] = (int16_t)v;
        }
    }
    *out = pcm;
    *outFrames = (int)frames;
    return 1;
}

/* ── voices ──────────────────────────────────────────────────────────── */

static int clampVoiceIndex(int id) {
    if (id < 1 || id > APAK_WAVMIX_MAX_VOICES) return -1;
    return id - 1;
}

static float clampUnit(float v) {
    if (!(v > 0.0f)) return 0.0f; /* also catches NaN */
    return v > 1.0f ? 1.0f : v;
}
static double clampRate(double v) {
    if (!(v > 0.0)) return 1.0;
    if (v < 0.5) return 0.5;
    return v > 4.0 ? 4.0 : v;
}

int apak_wavmixLoadMemory(const void *data, size_t len) {
    int16_t *pcm = NULL;
    int frames = 0, i;
    /* WAV first (effects), then Vorbis, then MP3 — all land in the same
     * 48 kHz stereo buffer every voice plays from, so an engine cannot tell
     * which decoder produced a sample. */
    if (!data || !len) return 0;
    if (!decodeWav((const unsigned char *)data, len, &pcm, &frames) &&
        !apak_oggDecode(data, len, &pcm, &frames) &&
        !apak_mp3Decode(data, len, &pcm, &frames))
        return 0;
    alsaInit();
    pthread_mutex_lock(&g_mu);
    for (i = 0; i < APAK_WAVMIX_MAX_SAMPLES; i++) {
        if (g_samples[i].used) continue;
        g_samples[i].pcm = pcm;
        g_samples[i].frames = frames;
        g_samples[i].used = 1;
        pthread_mutex_unlock(&g_mu);
        ensureWriter();
        return i + 1;
    }
    pthread_mutex_unlock(&g_mu);
    free(pcm);
    return 0; /* the sample table is full */
}

/* ── pushed PCM feeds ────────────────────────────────────────────────── */

/* 64 ms of slack: a player's write blocks until the mixer has pulled room,
 * exactly like a device with a small buffer. That back-pressure is what keeps
 * the player's own callback and position clock in step with playback instead
 * of letting a whole second of audio pile up ahead of the speakers. */
#define FEED_RING_FRAMES (APAK_WAVMIX_RATE * 64 / 1000)
#define FEED_WAIT_NS     (50 * 1000 * 1000)

typedef struct {
    int16_t *ring; /* 48 kHz stereo interleaved, cap frames */
    int cap, head, tail, used;
    int rate, channels;
    double pos;    /* output position between prev and the incoming frame */
    int16_t prev[2];
    int havePrev;
    float left, right;
    int playing, live; /* live: this slot is in use; used: ring occupancy */
    double consumed; /* frames the mixer really pulled */
    /* When the writer paces the mix, the block just pulled plays over the
     * next frames/R seconds: endNs is the monotonic time when every frame
     * pulled so far has been heard. */
    long long endNs;
    pthread_cond_t room;
} WavFeed;

static WavFeed g_feeds[APAK_WAVMIX_MAX_FEEDS];

static void ensureWriter(void) {
    if (g_writerStarted || writerDisabled()) return;
    g_writerStarted = 1;
    if (pthread_create(&g_writer, NULL, wavmixWriter, NULL) != 0) g_writerStarted = 0;
}

int apak_wavmixFeedOpen(int rate, int channels) {
    int i;
    if (rate < 4000 || rate > 192000 || channels < 1 || channels > 2) return 0;
    alsaInit();
    pthread_mutex_lock(&g_mu);
    for (i = 0; i < APAK_WAVMIX_MAX_FEEDS; i++) {
        WavFeed *f = &g_feeds[i];
        if (f->live) continue;
        memset(f, 0, sizeof *f);
        f->ring = (int16_t *)malloc(sizeof(int16_t) * APAK_WAVMIX_CHANNELS * FEED_RING_FRAMES);
        if (!f->ring) {
            pthread_mutex_unlock(&g_mu);
            return 0;
        }
        f->cap = FEED_RING_FRAMES;
        f->rate = rate;
        f->channels = channels;
        f->left = f->right = 1.0f;
        f->playing = 1;
        f->live = 1;
        pthread_cond_init(&f->room, NULL);
        pthread_mutex_unlock(&g_mu);
        ensureWriter();
        return i + 1;
    }
    pthread_mutex_unlock(&g_mu);
    return 0;
}

/* Converts the app's frames (its rate, its channel count) into the ring's
 * 48 kHz stereo, one output frame per position walked between the previous
 * and the incoming source frame. Returns how many source frames it took;
 * fewer than asked means the ring stayed full, and the caller paces itself. */
int apak_wavmixFeedWrite(int feed, const int16_t *pcm, int frames) {
    WavFeed *f;
    int i, accepted = 0;
    double step;
    if (feed < 1 || feed > APAK_WAVMIX_MAX_FEEDS || !pcm || frames <= 0) return 0;
    pthread_mutex_lock(&g_mu);
    f = &g_feeds[feed - 1];
    if (!f->live) {
        pthread_mutex_unlock(&g_mu);
        return 0;
    }
    step = (double)f->rate / (double)APAK_WAVMIX_RATE;
    for (i = 0; i < frames; i++) {
        accepted = i; /* this frame is only taken once its outputs are in */
        while (f->live && f->pos < 1.0) {
            int c;
            if (f->used >= f->cap) {
                struct timespec until;
                clock_gettime(CLOCK_REALTIME, &until);
                until.tv_nsec += FEED_WAIT_NS;
                if (until.tv_nsec >= 1000000000L) {
                    until.tv_sec += 1;
                    until.tv_nsec -= 1000000000L;
                }
                pthread_cond_timedwait(&f->room, &g_mu, &until);
                if (!f->live) break;
                if (f->used >= f->cap) {
                    pthread_mutex_unlock(&g_mu);
                    return accepted; /* still full: the caller paces */
                }
            }
            for (c = 0; c < APAK_WAVMIX_CHANNELS; c++) {
                int sc = f->channels == 1 ? 0 : c;
                double b = (double)pcm[(size_t)i * (size_t)f->channels + (size_t)sc];
                double a = f->havePrev ? (double)f->prev[sc] : b;
                double v = a + (b - a) * (f->pos > 0.0 ? f->pos : 0.0);
                if (v > 32767.0) v = 32767.0;
                if (v < -32768.0) v = -32768.0;
                f->ring[(size_t)f->head * APAK_WAVMIX_CHANNELS + (size_t)c] = (int16_t)v;
            }
            f->head = (f->head + 1) % f->cap;
            f->used++;
            f->pos += step;
        }
        if (!f->live) break; /* closed under us */
        f->prev[0] = pcm[(size_t)i * (size_t)f->channels];
        f->prev[1] = pcm[(size_t)i * (size_t)f->channels + (f->channels == 1 ? 0 : 1)];
        f->havePrev = 1;
        f->pos -= 1.0;
        accepted = i + 1;
    }
    pthread_mutex_unlock(&g_mu);
    return accepted;
}

void apak_wavmixFeedSetVolume(int feed, float left, float right) {
    if (feed < 1 || feed > APAK_WAVMIX_MAX_FEEDS) return;
    pthread_mutex_lock(&g_mu);
    if (g_feeds[feed - 1].live) {
        g_feeds[feed - 1].left = clampUnit(left);
        g_feeds[feed - 1].right = clampUnit(right);
    }
    pthread_mutex_unlock(&g_mu);
}

void apak_wavmixFeedSetPlaying(int feed, int playing) {
    if (feed < 1 || feed > APAK_WAVMIX_MAX_FEEDS) return;
    pthread_mutex_lock(&g_mu);
    if (g_feeds[feed - 1].live) g_feeds[feed - 1].playing = playing ? 1 : 0;
    pthread_mutex_unlock(&g_mu);
}

void apak_wavmixFeedClose(int feed) {
    WavFeed *f;
    if (feed < 1 || feed > APAK_WAVMIX_MAX_FEEDS) return;
    pthread_mutex_lock(&g_mu);
    f = &g_feeds[feed - 1];
    if (f->live) {
        f->live = 0;
        pthread_cond_broadcast(&f->room); /* wake a blocked writer */
        pthread_cond_destroy(&f->room);
        free(f->ring);
        f->ring = NULL;
    }
    pthread_mutex_unlock(&g_mu);
}

double apak_wavmixFeedPosition(int feed) {
    double pos = 0.0;
    if (feed < 1 || feed > APAK_WAVMIX_MAX_FEEDS) return 0.0;
    pthread_mutex_lock(&g_mu);
    if (g_feeds[feed - 1].live) pos = g_feeds[feed - 1].consumed;
    pthread_mutex_unlock(&g_mu);
    return pos;
}

/* Frames the listener has heard by now. When the writer thread paces the
 * mixer, the block it just pulled is not heard all at once: it plays over the
 * next block time, so the position ramps continuously at 48 kHz from the end
 * of the previous block to the end of the current one (and stops at consumed
 * while the feed is dry or paused). Without the writer (WAVMIX_NO_THREAD
 * tests) the caller owns the clock and frames count as heard as soon as they
 * are mixed. */
double apak_wavmixFeedPlayed(int feed) {
    double played = 0.0;
    if (feed < 1 || feed > APAK_WAVMIX_MAX_FEEDS) return 0.0;
    pthread_mutex_lock(&g_mu);
    {
        WavFeed *f = &g_feeds[feed - 1];
        if (f->live) {
            if (writerDisabled()) {
                played = f->consumed;
            } else {
                long long left = f->endNs - nowNs();
                played = left > 0 ? f->consumed - (double)left * (double)APAK_WAVMIX_RATE / 1e9
                                  : f->consumed;
                if (played < 0.0) played = 0.0;
            }
        }
    }
    pthread_mutex_unlock(&g_mu);
    return played;
}

int apak_wavmixFeedActive(void) {
    int i, n = 0;
    pthread_mutex_lock(&g_mu);
    for (i = 0; i < APAK_WAVMIX_MAX_FEEDS; i++)
        if (g_feeds[i].live) n++;
    pthread_mutex_unlock(&g_mu);
    return n;
}

int apak_wavmixStreamPlaying(int stream) {
    int i = clampVoiceIndex(stream), playing;
    if (i < 0) return 0;
    pthread_mutex_lock(&g_mu);
    playing = g_voices[i].used && !g_voices[i].paused;
    pthread_mutex_unlock(&g_mu);
    return playing;
}

/* 1 while the voice is still there and paused (not playing and not ended). */
int apak_wavmixStreamPaused(int stream) {
    int i = clampVoiceIndex(stream), paused;
    if (i < 0) return 0;
    pthread_mutex_lock(&g_mu);
    paused = g_voices[i].used && g_voices[i].paused;
    pthread_mutex_unlock(&g_mu);
    return paused;
}

void apak_wavmixSetPosition(int stream, double frame) {
    int i = clampVoiceIndex(stream);
    if (i < 0) return;
    if (!(frame > 0.0)) frame = 0.0;
    pthread_mutex_lock(&g_mu);
    if (g_voices[i].used) {
        int frames = g_samples[g_voices[i].sample].frames;
        if (frame > (double)frames) frame = (double)frames;
        g_voices[i].pos = frame;
    }
    pthread_mutex_unlock(&g_mu);
}

int apak_wavmixPlay(int sample, float left, float right, int loop, float rate) {
    int i, voice = -1;
    if (sample < 1 || sample > APAK_WAVMIX_MAX_SAMPLES) return 0;
    pthread_mutex_lock(&g_mu);
    if (!g_samples[sample - 1].used) {
        pthread_mutex_unlock(&g_mu);
        return 0;
    }
    for (i = 0; i < APAK_WAVMIX_MAX_VOICES; i++) {
        if (!g_voices[i].used) {
            voice = i;
            break;
        }
    }
    if (voice < 0) {
        pthread_mutex_unlock(&g_mu);
        return 0; /* every voice is busy */
    }
    g_voices[voice].sample = sample - 1;
    g_voices[voice].pos = 0.0;
    g_voices[voice].step = clampRate((double)rate);
    g_voices[voice].left = clampUnit(left);
    g_voices[voice].right = clampUnit(right);
    g_voices[voice].loop = loop;
    g_voices[voice].paused = 0;
    g_voices[voice].used = 1;
    pthread_mutex_unlock(&g_mu);
    return voice + 1;
}

void apak_wavmixStop(int stream) {
    int i = clampVoiceIndex(stream);
    if (i < 0) return;
    pthread_mutex_lock(&g_mu);
    g_voices[i].used = 0;
    g_voices[i].paused = 0;
    pthread_mutex_unlock(&g_mu);
}

void apak_wavmixPause(int stream, int paused) {
    int i = clampVoiceIndex(stream);
    if (i < 0) return;
    pthread_mutex_lock(&g_mu);
    if (g_voices[i].used) g_voices[i].paused = paused ? 1 : 0;
    pthread_mutex_unlock(&g_mu);
}

void apak_wavmixSetVolume(int stream, float left, float right) {
    int i = clampVoiceIndex(stream);
    if (i < 0) return;
    pthread_mutex_lock(&g_mu);
    if (g_voices[i].used) {
        g_voices[i].left = clampUnit(left);
        g_voices[i].right = clampUnit(right);
    }
    pthread_mutex_unlock(&g_mu);
}

void apak_wavmixSetRate(int stream, float rate) {
    int i = clampVoiceIndex(stream);
    if (i < 0) return;
    pthread_mutex_lock(&g_mu);
    if (g_voices[i].used) g_voices[i].step = clampRate((double)rate);
    pthread_mutex_unlock(&g_mu);
}

void apak_wavmixSetLoop(int stream, int loop) {
    int i = clampVoiceIndex(stream);
    if (i < 0) return;
    pthread_mutex_lock(&g_mu);
    if (g_voices[i].used) g_voices[i].loop = loop;
    pthread_mutex_unlock(&g_mu);
}

int apak_wavmixUnload(int sample) {
    int i, loaded;
    if (sample < 1 || sample > APAK_WAVMIX_MAX_SAMPLES) return 0;
    pthread_mutex_lock(&g_mu);
    loaded = g_samples[sample - 1].used;
    if (loaded) {
        for (i = 0; i < APAK_WAVMIX_MAX_VOICES; i++)
            if (g_voices[i].used && g_voices[i].sample == sample - 1) g_voices[i].used = 0;
        free(g_samples[sample - 1].pcm);
        g_samples[sample - 1].pcm = NULL;
        g_samples[sample - 1].frames = 0;
        g_samples[sample - 1].used = 0;
    }
    pthread_mutex_unlock(&g_mu);
    return loaded;
}

void apak_wavmixReleaseAll(void) {
    int i;
    pthread_mutex_lock(&g_mu);
    for (i = 0; i < APAK_WAVMIX_MAX_VOICES; i++) g_voices[i].used = 0;
    pthread_mutex_unlock(&g_mu);
}

/* ── the mix ─────────────────────────────────────────────────────────── */

static int mixLocked(int16_t *out, int frames) {
    int v, playing = 0;
    if (frames <= 0) return 0;
    if (g_accFrames < frames) {
        int32_t *next = realloc(g_acc, sizeof(int32_t) * (size_t)frames * APAK_WAVMIX_CHANNELS);
        if (!next) {
            memset(out, 0, sizeof(int16_t) * (size_t)frames * APAK_WAVMIX_CHANNELS);
            return 0;
        }
        g_acc = next;
        g_accFrames = frames;
    }
    memset(g_acc, 0, sizeof(int32_t) * (size_t)frames * APAK_WAVMIX_CHANNELS);
    for (v = 0; v < APAK_WAVMIX_MAX_VOICES; v++) {
        WavVoice *voice = &g_voices[v];
        const WavSample *s;
        int f;
        if (!voice->used || voice->paused) continue;
        s = &g_samples[voice->sample];
        if (!s->used || s->frames <= 0) {
            voice->used = 0;
            continue;
        }
        for (f = 0; f < frames; f++) {
            long i0;
            int c;
            double frac;
            if ((long)voice->pos >= s->frames) {
                if (voice->loop == -1) {
                    voice->pos -= (double)s->frames;
                } else if (voice->loop > 0) {
                    voice->loop--;
                    voice->pos -= (double)s->frames;
                } else {
                    voice->used = 0;
                    break;
                }
                if (voice->pos < 0.0) voice->pos = 0.0;
            }
            i0 = (long)voice->pos;
            if (i0 >= s->frames) i0 = s->frames - 1;
            frac = voice->pos - (double)i0;
            for (c = 0; c < APAK_WAVMIX_CHANNELS; c++) {
                long i1 = i0 + 1 < s->frames ? i0 + 1 : i0;
                float a = (float)s->pcm[(size_t)i0 * APAK_WAVMIX_CHANNELS + (size_t)c];
                float b = (float)s->pcm[(size_t)i1 * APAK_WAVMIX_CHANNELS + (size_t)c];
                float value = a + (b - a) * (float)frac;
                float gain = c == 0 ? voice->left : voice->right;
                g_acc[(size_t)f * APAK_WAVMIX_CHANNELS + (size_t)c] += (int32_t)(value * gain);
            }
            voice->pos += voice->step;
        }
        if (voice->used) playing++;
    }
    /* Pushed PCM feeds: the same accumulator as the voices, so an app's own
     * decoded audio and a decoded sample are one mix, not two devices. */
    for (v = 0; v < APAK_WAVMIX_MAX_FEEDS; v++) {
        WavFeed *f = &g_feeds[v];
        int fr, dry = 0, taken = 0;
        if (!f->live || !f->playing) continue;
        for (fr = 0; fr < frames; fr++) {
            int c;
            if (f->used == 0) {
                dry = 1; /* underrun: silence for the rest of the period */
                break;
            }
            for (c = 0; c < APAK_WAVMIX_CHANNELS; c++) {
                float gain = c == 0 ? f->left : f->right;
                g_acc[(size_t)fr * APAK_WAVMIX_CHANNELS + (size_t)c] +=
                    (int32_t)((float)f->ring[(size_t)f->tail * APAK_WAVMIX_CHANNELS + (size_t)c] * gain);
            }
            f->tail = (f->tail + 1) % f->cap;
            f->used--;
            f->consumed += 1.0;
            taken++;
        }
        if (taken > 0 && !writerDisabled()) {
            /* Those frames are scheduled after whatever is already queued
             * (or from now when queue is empty/dry) and play over taken/R
             * seconds at 48 kHz. */
            long long now = nowNs();
            long long start = f->endNs > now ? f->endNs : now;
            f->endNs = start + (long long)((double)taken * 1e9 / (double)APAK_WAVMIX_RATE + 0.5);
        }
        if (f->used < f->cap) pthread_cond_broadcast(&f->room);
        playing++;
        (void)dry;
    }
    for (v = 0; v < frames * APAK_WAVMIX_CHANNELS; v++) {
        int32_t s = g_acc[v];
        if (s > 32767) s = 32767;
        if (s < -32768) s = -32768;
        out[v] = (int16_t)s;
    }
    return playing;
}

int apak_wavmixMix(int16_t *out, int frames) {
    int playing;
    if (!out || frames <= 0) return 0;
    pthread_mutex_lock(&g_mu);
    playing = mixLocked(out, frames);
    pthread_mutex_unlock(&g_mu);
    return playing;
}

/* The writer: mix a period, write it to ALSA, or wait the same length when
 * there is no sound device. */
static void *wavmixWriter(void *arg) {
    int16_t buf[WAVMIX_PERIOD * APAK_WAVMIX_CHANNELS];
    void *pcm = NULL;
    struct timespec period;
    (void)arg;
    period.tv_sec = 0;
    period.tv_nsec = (long)((double)WAVMIX_PERIOD / (double)APAK_WAVMIX_RATE * 1e9);
    if (g_alsa.lib && g_alsa.pcmOpen(&pcm, "default", ALSA_STREAM_PLAYBACK, 0, NULL) == 0) {
        g_alsa.pcmSetParams(pcm, ALSA_PCM_FORMAT_S16_LE, APAK_WAVMIX_CHANNELS, APAK_WAVMIX_RATE, 1,
                            ALSA_LATENCY_US, ALSA_RW_INTERLEAVED);
    } else {
        pcm = NULL;
    }
    for (;;) {
        int playing = apak_wavmixMix(buf, WAVMIX_PERIOD);
        if (pcm) {
            long n = g_alsa.pcmWritei(pcm, buf, WAVMIX_PERIOD);
            if (n < 0) {
                g_alsa.pcmClose(pcm);
                pcm = NULL;
                fprintf(stderr, WAVMIX_TAG "writing to ALSA failed — continuing silently\n");
            }
        } else if (playing > 0) {
            nanosleep(&period, NULL);
        } else {
            /* Nothing playing: still wait, so a later play is not starved of
             * real time, but do it in longer steps to leave the CPU alone. */
            struct timespec idle;
            idle.tv_sec = 0;
            idle.tv_nsec = period.tv_nsec * 4;
            nanosleep(&idle, NULL);
        }
    }
    return NULL;
}

int apak_wavmixActiveVoices(void) {
    int i, n = 0;
    pthread_mutex_lock(&g_mu);
    for (i = 0; i < APAK_WAVMIX_MAX_VOICES; i++)
        if (g_voices[i].used && !g_voices[i].paused) n++;
    pthread_mutex_unlock(&g_mu);
    return n;
}

int apak_wavmixSampleFrames(int sample) {
    int frames;
    if (sample < 1 || sample > APAK_WAVMIX_MAX_SAMPLES) return 0;
    pthread_mutex_lock(&g_mu);
    frames = g_samples[sample - 1].used ? g_samples[sample - 1].frames : 0;
    pthread_mutex_unlock(&g_mu);
    return frames;
}

double apak_wavmixStreamPosition(int stream) {
    int i = clampVoiceIndex(stream);
    double pos = 0.0;
    if (i < 0) return 0.0;
    pthread_mutex_lock(&g_mu);
    if (g_voices[i].used) pos = g_voices[i].pos;
    pthread_mutex_unlock(&g_mu);
    return pos;
}
