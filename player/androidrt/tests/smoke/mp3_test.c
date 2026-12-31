/* mp3_test.c — MP3 is decoded into the mixer's PCM format.
 *
 * MP3 is the one common audio format the runtime's mixer did not read: its
 * sample decoder took RIFF/WAVE and Ogg Vorbis, so a title whose effects or
 * music are .mp3 got silence and a "not decoded" log line. This test decodes a
 * real MP3 stream (fixture_mp3.h: 0.5 s of 440 Hz sine, 44.1 kHz, mono,
 * 32 kbps, 19 MPEG-1 Layer III frames, made with ffmpeg) three ways:
 *
 *   1. through src/mp3dec.c directly: the source's own rate and channels,
 *      the resampled 48 kHz frame count, and a non-silent result;
 *   2. through the mixer's entry point (apak_wavmixLoadMemory): a sample that
 *      plays, mixes audibly and advances its voice;
 *   3. through android.media.MediaPlayer: a .mp3 file on the card is
 *      prepared, its duration reported, and the player's own audio reaches
 *      the sink.
 *
 * No decoder binary, no device and no runner: the mixer paces silently when
 * there is no sound device, and the writer thread is off so the test owns
 * the clock.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>

#include "actbridge.h"
#include "fixture_mp3.h"
#include "jni.h"
#include "mp3dec.h"
#include "wavmix.h"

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

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

static int call(ApakJObject *self, const char *name, const char *sig, ApakJValue *args, ApakJValue *ret) {
    ApakJValue r;
    memset(&r, 0, sizeof r);
    if (apak_jniCallMethod(NULL, self, name, sig, args, &r) != 0) return -1;
    if (ret) *ret = r;
    return 0;
}
static int callInt(ApakJObject *self, const char *name, const char *sig) {
    ApakJValue r;
    if (call(self, name, sig, NULL, &r) != 0) return -1;
    return r.i;
}
static int callBool(ApakJObject *self, const char *name, const char *sig) {
    ApakJValue r;
    if (call(self, name, sig, NULL, &r) != 0) return -1;
    return r.z;
}

/* mixRms plays a sample and mixes `frames` 48 kHz frames of it, returning the
 * RMS of what the mix carried. */
static double mixRms(int sample, int frames) {
    int16_t *buf;
    double sum = 0.0;
    long i;
    int stream;
    if (sample <= 0 || frames <= 0) return 0.0;
    buf = (int16_t *)malloc(sizeof(int16_t) * APAK_WAVMIX_CHANNELS * (size_t)frames);
    if (!buf) return 0.0;
    stream = apak_wavmixPlay(sample, 1.0f, 1.0f, 0, 1.0f);
    if (!stream) {
        free(buf);
        return 0.0;
    }
    apak_wavmixMix(buf, frames);
    for (i = 0; i < (long)APAK_WAVMIX_CHANNELS * frames; i++) sum += (double)buf[i] * (double)buf[i];
    apak_wavmixStop(stream);
    free(buf);
    return sqrt(sum / (double)(APAK_WAVMIX_CHANNELS * frames));
}

int main(void) {
    static ApakJniConfig cfg;
    static char rootBuf[1024], filesBuf[1024], externalBuf[1024], obbBuf[1024], cacheBuf[1024];
    const char *root = getenv("MP3TEST_ROOT");
    char pathBuf[1200];
    int16_t *pcm = NULL;
    int frames = 0, rate = 0, channels = 0, sample;
    double rms;

    setvbuf(stdout, NULL, _IONBF, 0);
    putenv((char *)"WAVMIX_NO_THREAD=1");
    if (!root || !*root) root = "mp3-data";

    /* 1. The decoder itself: a real 44.1 kHz mono MP3 into 48 kHz stereo. */
    printf("  fixture: %u bytes\n", (unsigned)kFixtureMp3Len);
    check(apak_mp3Decode(kFixtureMp3, kFixtureMp3Len, &pcm, &frames), "a real MP3 stream decodes", NULL);
    apak_mp3Source(&rate, &channels);
    {
        char buf[96];
        snprintf(buf, sizeof buf, "rate=%d channels=%d", rate, channels);
        check(rate == 44100 && channels == 1, "the decoder reports the stream's own rate and channels", buf);
    }
    {
        /* 0.5 s at 44.1 kHz is 22,050 source frames; at 48 kHz that is 24,000.
         * MP3 frames are 1,152 samples, so the encoder's delay and padding can
         * move the count by up to two frames (about 2,500 output frames). */
        char buf[96];
        snprintf(buf, sizeof buf, "frames=%d", frames);
        check(frames >= 22000 && frames <= 26500, "the 44.1 kHz mono stream is resampled to 48 kHz", buf);
    }
    if (pcm && frames > 0) {
        double sum = 0.0;
        long i;
        for (i = 0; i < (long)APAK_WAVMIX_CHANNELS * frames; i++) sum += (double)pcm[i] * (double)pcm[i];
        rms = sqrt(sum / (double)(APAK_WAVMIX_CHANNELS * frames));
        printf("  decoded RMS: %.0f over %d frames\n", rms, frames);
        check(rms > 500.0, "the decoded PCM is audible (nonzero RMS)", NULL);
        check(pcm[0] == pcm[1], "a mono MP3 is centred on both channels", NULL);
    }
    free(pcm);

    /* 2. Through the mixer's own entry point: a sample that plays and mixes. */
    sample = apak_wavmixLoadMemory(kFixtureMp3, kFixtureMp3Len);
    check(sample > 0, "apak_wavmixLoadMemory takes an MP3 stream", NULL);
    if (sample > 0) {
        frames = apak_wavmixSampleFrames(sample);
        check(frames > 0, "the mixer holds the decoded MP3 as a sample", NULL);
        rms = mixRms(sample, frames);
        printf("  mixed RMS: %.0f\n", rms);
        check(rms > 500.0, "the MP3 sample's mix is audible", NULL);
        apak_wavmixUnload(sample);
    }

    /* Not every byte stream is MP3: garbage must be refused, not decoded as
     * noise. */
    {
        unsigned char junk[256];
        size_t i;
        for (i = 0; i < sizeof junk; i++) junk[i] = (unsigned char)(i * 37u + 11u);
        pcm = (int16_t *)1;
        frames = -1;
        check(!apak_mp3Decode(junk, sizeof junk, &pcm, &frames) && pcm == NULL && frames == 0,
              "bytes that hold no MP3 frame are refused", NULL);
        check(apak_wavmixLoadMemory(junk, sizeof junk) == 0, "the mixer refuses them too", NULL);
    }

    /* 3. The app's path: MediaPlayer over a .mp3 file, through JNI. */
    mkdir(root, 0755);
    snprintf(pathBuf, sizeof pathBuf, "%s/song.mp3", root);
    {
        FILE *f = fopen(pathBuf, "wb");
        size_t wrote = f ? fwrite(kFixtureMp3, 1, kFixtureMp3Len, f) : 0;
        if (f) fclose(f);
        check(wrote == kFixtureMp3Len, "the MP3 fixture is written as a .mp3 file", pathBuf);
    }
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
    cfg.packageName = "com.example.audio";
    cfg.activityClass = "com.example.audio.MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "game.apk";
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 320;
    cfg.panelH = 480;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    apak_jniInit(&cfg);
    check(apak_jniEnabled(), "the Java environment started", NULL);

    {
        ApakJObject *mp = apak_jniNewInstance("android/media/MediaPlayer");
        ApakJValue a[2];
        int duration, position, stream;
        check(mp != NULL, "a MediaPlayer object is created", NULL);
        if (mp) {
            check(call(mp, "<init>", "()V", NULL, NULL) == 0, "MediaPlayer() constructs", NULL);
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewString(pathBuf);
            check(call(mp, "setDataSource", "(Ljava/lang/String;)V", a, NULL) == 0,
                  "setDataSource takes the .mp3 path", NULL);
            check(call(mp, "prepare", "()V", NULL, NULL) == 0, "prepare() decodes the MP3", NULL);
            duration = callInt(mp, "getDuration", "()I");
            printf("  MediaPlayer reports %d ms for the 0.5 s MP3\n", duration);
            check(duration >= 400 && duration <= 650, "getDuration() is the MP3's own length", NULL);
            check(call(mp, "start", "()V", NULL, NULL) == 0, "start() plays it", NULL);
            check(callBool(mp, "isPlaying", "()Z") == 1, "isPlaying() is true while it sounds", NULL);
            {
                int16_t *buf = (int16_t *)malloc(sizeof(int16_t) * APAK_WAVMIX_CHANNELS * 24000);
                double sum = 0.0;
                long i;
                if (buf) {
                    apak_wavmixMix(buf, 24000);
                    for (i = 0; i < (long)APAK_WAVMIX_CHANNELS * 24000; i++) sum += (double)buf[i] * (double)buf[i];
                    free(buf);
                }
                rms = sqrt(sum / (double)(APAK_WAVMIX_CHANNELS * 24000));
                printf("  mixed RMS from MediaPlayer: %.0f\n", rms);
                check(rms > 500.0, "the player's MP3 reaches the sink as audible PCM", NULL);
            }
            position = callInt(mp, "getCurrentPosition", "()I");
            printf("  position after 0.5 s of mixing: %d ms\n", position);
            check(position >= 400 && position <= 650, "getCurrentPosition() follows the MP3 clock", NULL);
            check(call(mp, "pause", "()V", NULL, NULL) == 0 && callBool(mp, "isPlaying", "()Z") == 0,
                  "pause() stops the sound", NULL);
            check(call(mp, "release", "()V", NULL, NULL) == 0, "release() gives the track back", NULL);
        }
        (void)stream;
    }
    apak_jniReport();
    remove(pathBuf);

    if (failures) {
        printf("\nFAILED: %d check(s)\n", failures);
        return 1;
    }
    printf("\nSUCCESS: every MP3 check passed\n");
    return 0;
}
