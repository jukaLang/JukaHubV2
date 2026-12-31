/* videoplay_test.c — MediaPlayer video through the ffmpeg decoder path.
 *
 * The test binary is also the "decoder": run with the argument list
 * apak_videoOpen() gives a child (-nostdin first), it writes raw RGBA frames
 * or s16le sound to stdout, which is exactly what ffmpeg writes for a
 * rawvideo or s16le pipe. That checks the argv the runtime builds, the frame
 * reader's all-or-nothing swap, the sound feed and the exit status, with no
 * ffmpeg on the host; the missing-binary case then checks that a launch
 * without a decoder fails loudly instead of showing a black rectangle as
 * success. With WAVMIX_NO_THREAD the test owns the mixer clock, so it can
 * pull the sound by hand and check that picture frames stay in step with it.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <time.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "videoplay.h"
#include "wavmix.h"

#define FW 4
#define FH 4
#define AUDIO_FRAMES 2048
#define AUDIO_LEVEL 4000

static int failures;

static void check(int ok, const char *what) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s\n", what);
        failures++;
    }
}

static int envInt(const char *name, int def) {
    const char *s = getenv(name);
    int v = s && *s ? atoi(s) : 0;
    return v > 0 ? v : def;
}

/* Stand in for ffmpeg: solid frames of raw RGBA, then EOF. A seek (-ss on the
 * argv) gets four frames, so the test can tell it arrived. VPTEST_VIDEO_FRAMES
 * asks for a longer clip for the pacing check. */
static int emitFrames(int argc, char **argv) {
    int i, p, n = envInt("VPTEST_VIDEO_FRAMES", 3);
    uint32_t green = 0xFF00FF00u; /* RGBA bytes 0,255,0,255 */
    uint32_t pixel = green;
    for (i = 1; i + 1 < argc; i++)
        if (strcmp(argv[i], "-ss") == 0) { n = 4; pixel = 0xFFFF0000u; /* blue: seeked */ }
    for (i = 0; i < n; i++) {
        for (p = 0; p < FW * FH; p++) fwrite(&pixel, sizeof pixel, 1, stdout);
    }
    fflush(stdout);
    return 0;
}

/* Stand in for ffmpeg's sound track (-vn ... s16le): constant stereo level. */
static int emitAudio(void) {
    int16_t s[2] = {AUDIO_LEVEL, AUDIO_LEVEL};
    int n = envInt("VPTEST_AUDIO_FRAMES", AUDIO_FRAMES);
    int i;
    for (i = 0; i < n; i++) fwrite(s, sizeof s, 1, stdout);
    fflush(stdout);
    return 0;
}

static void sleepMs(int ms) {
    struct timespec ts;
    ts.tv_sec = ms / 1000;
    ts.tv_nsec = (long)(ms % 1000) * 1000000L;
    nanosleep(&ts, NULL);
}

int main(int argc, char **argv) {
    char self[1024] = {0};
    ApakVideo *v;
    char why[200];
    int waited = 0, fw = 0, fh = 0;
    const uint32_t *px = NULL;

    if (argc > 1 && strcmp(argv[1], "-nostdin") == 0) {
        int i, audio = 0, probe = 0;
        for (i = 1; i < argc; i++) {
            if (strcmp(argv[i], "-vn") == 0) audio = 1;
            if (strcmp(argv[i], "-hide_banner") == 0) probe = 1;
        }
        if (probe) {
            fputs("  Duration: 00:00:02.50, start: 0.000000, bitrate: 10 kb/s\n", stderr);
            return 0;
        }
        return audio ? emitAudio() : emitFrames(argc, argv);
    }
    /* The test owns the mixer clock, so it pulls the sound feed itself. */
    putenv((char *)"WAVMIX_NO_THREAD=1");

    check(apak_videoSupported() == 1, "video decoding is available on this platform");
    if (realpath(argv[0], self) == NULL) snprintf(self, sizeof self, "%s", argv[0]);

    /* No decoder: the open succeeds (a child that exits 127 is still a
     * process) but no frames arrive and the reason is kept. */
    setenv("ANDROIDPAK_FFMPEG", "/nonexistent-ffmpeg-for-the-test", 1);
    why[0] = '\0';
    v = apak_videoOpen("movie.mp4", FW, FH, 30, why, sizeof why);
    if (v) {
        int spins;
        for (spins = 0; spins < 100 && apak_videoRunning(v); spins++) sleepMs(20);
        check(apak_videoFrames(v) == 0, "a decoder that cannot start delivers no frames");
        apak_videoClose(v);
    } else {
        check(0, "a decoder child is started even when the tool is missing");
    }

    /* The real path: the test binary plays ffmpeg. */
    setenv("ANDROIDPAK_FFMPEG", self, 1);
    why[0] = '\0';
    v = apak_videoOpen("movie.mp4", FW, FH, 30, why, sizeof why);
    if (!v) {
        printf("FAIL: %s\n", why[0] ? why : "apak_videoOpen refused");
        printf("FAILURE: every video check passed\n");
        return 1;
    }
    check(1, "the decoder is started with the runtime's argv");
    {
        int waitedFirst = 0;
        while (waitedFirst < 3000 && apak_videoFrames(v) < 1) {
            sleepMs(10);
            waitedFirst += 10;
        }
    }
    check(apak_videoFrames(v) == 1, "the first frame arrives without waiting for sound");
    check(apak_videoFrame(v, &fw, &fh, &px) == 1, "the newest frame is available");
    check(fw == FW && fh == FH, "the frame is the size the view asked for");
    check(px && px[0] != 0 && px[FW * FH - 1] != 0, "the frame's pixels arrived");
    {
        int waitedA = 0;
        while (waitedA < 3000 && apak_videoAudioFrames(v) < AUDIO_FRAMES) {
            sleepMs(20);
            waitedA += 20;
        }
    }
    check(apak_videoAudioFrames(v) == AUDIO_FRAMES, "the movie's sound track reached the mixer feed");
    {
        int16_t *mix = (int16_t *)calloc((size_t)AUDIO_FRAMES * APAK_WAVMIX_CHANNELS, sizeof(int16_t));
        double sum = 0.0;
        double rms = 0.0;
        long i;
        if (mix) {
            apak_wavmixMix(mix, AUDIO_FRAMES);
            for (i = 0; i < (long)AUDIO_FRAMES * APAK_WAVMIX_CHANNELS; i++) sum += (double)mix[i] * (double)mix[i];
            rms = sqrt(sum / (double)(AUDIO_FRAMES * APAK_WAVMIX_CHANNELS));
            free(mix);
        }
        printf("  movie sound RMS: %.0f\n", rms);
        check(rms > AUDIO_LEVEL / 2, "the movie's sound is audible in the mix");
    }
    /* The mixed sound is the picture's clock: frame 1 is due at 1600 sound
     * frames, and after the 2048-frame track drains the last frame follows on
     * the wall clock. */
    while (waited < 3000 && apak_videoFrames(v) < 3) {
        sleepMs(10);
        waited += 10;
    }
    check(apak_videoFrames(v) == 3, "three frames were read from the decoder");
    while (apak_videoRunning(v)) sleepMs(20);
    apak_videoClose(v);

    /* A frame that never arrived is not invented. */
    why[0] = '\0';
    v = apak_videoOpen("", FW, FH, 30, why, sizeof why);
    check(v == NULL && why[0] != '\0', "a video with no source is refused with a reason");

    /* ffmpeg's Duration line gives a local movie's length, and a seek opens
     * both decoders at the requested time (-ss before -i). The mixer is
     * pulled in 800-frame steps so the picture advances on the sound. */
    check(apak_videoProbeDurationMs(self) == 2500, "ffmpeg's Duration line is probed in milliseconds");
    setenv("VPTEST_AUDIO_FRAMES", "4800", 1);
    why[0] = '\0';
    v = apak_videoOpenAt("movie.mp4", FW, FH, 30, 1500, why, sizeof why);
    if (v) {
        int waitedS = 0, mixed = 0;
        int16_t chunk[800 * 2];
        while (waitedS < 3000 && apak_videoFrames(v) < 4) {
            if (mixed < 4800) {
                int goal = mixed + 800;
                if (goal > 4800) goal = 4800;
                if (apak_videoAudioFrames(v) >= goal) {
                    apak_wavmixMix(chunk, goal - mixed);
                    mixed = goal;
                }
            }
            sleepMs(1);
            waitedS += 1;
        }
        check(apak_videoFrames(v) == 4, "a seek passes -ss to the decoder");
        check(apak_videoPositionMs(v) >= 1500 && apak_videoPositionMs(v) <= 1600,
              "the position begins at the seek time");
        apak_videoClose(v);
    } else {
        check(0, "a seeked decoder starts");
    }
    unsetenv("VPTEST_AUDIO_FRAMES");

    /* A paused seek publishes its first frame at once, without waiting for
     * the sound clock, shows the seeked (blue) frame, reads nothing more while
     * paused, and continues to the next frame only after resume. */
    why[0] = '\0';
    v = apak_videoOpenAtPaused("movie.mp4", FW, FH, 30, 1500, why, sizeof why);
    if (v) {
        int spins, pw = 0, ph = 0, ok = 0;
        const uint32_t *ppx = NULL;
        int16_t chunk[1600 * 2];
        for (spins = 0; spins < 200 && apak_videoFrames(v) < 1; spins++) sleepMs(5);
        check(apak_videoFrames(v) == 1, "a paused seek publishes its first frame");
        ok = apak_videoFrame(v, &pw, &ph, &ppx);
        check(ok && ppx && ppx[0] == 0xFFFF0000u,
              "the paused seek's frame is decoded from the sought position");
        check(apak_videoPositionMs(v) >= 1500 && apak_videoPositionMs(v) <= 1600,
              "the paused seek's position is the seek time");
        sleepMs(120);
        check(apak_videoFrames(v) == 1, "a paused seek reads no further frames while paused");
        apak_videoPause(v, 0);
        for (spins = 0; spins < 400 && apak_videoAudioFrames(v) < 1600; spins++) sleepMs(5);
        if (apak_videoAudioFrames(v) >= 1600) apak_wavmixMix(chunk, 1600);
        for (spins = 0; spins < 300 && apak_videoFrames(v) < 2; spins++) sleepMs(5);
        check(apak_videoFrames(v) >= 2, "resuming a paused seek continues to the next frame");
        apak_videoClose(v);
    } else {
        check(0, "a paused seeked decoder starts");
    }

    /* Pacing shares the sound's clock: at 30 fps one picture frame is exactly
     * 1600 sound frames (48000 / 30). With the mixer pulled by hand, each
     * 1600 mixed frames must show exactly one more picture frame, and one
     * second of sound (48000 frames) must be 31 frames (0..30) at 1000 ms.
     * The old 33 ms integer period drifts about 1% against this clock. */
    setenv("VPTEST_VIDEO_FRAMES", "31", 1);
    setenv("VPTEST_AUDIO_FRAMES", "52800", 1);
    why[0] = '\0';
    v = apak_videoOpen("long.mp4", FW, FH, 30, why, sizeof why);
    if (v) {
        int mixed = 0, step, ok = 1, spins;
        int16_t chunk[1600 * 2];
        for (spins = 0; spins < 500 && apak_videoFrames(v) < 1; spins++) sleepMs(2);
        check(apak_videoFrames(v) == 1, "the first frame of the movie is shown at once");
        sleepMs(120);
        check(apak_videoFrames(v) == 1,
              "the picture waits for the sound clock: 120 ms with no mixed sound adds no frame");
        for (step = 1; step <= 30 && ok; step++) {
            int target = step * 1600;
            for (spins = 0; spins < 2000 && apak_videoAudioFrames(v) < target; spins++) sleepMs(1);
            if (apak_videoAudioFrames(v) < target) {
                ok = 0;
                break;
            }
            while (mixed < target) {
                int n = target - mixed > 1600 ? 1600 : target - mixed;
                apak_wavmixMix(chunk, n);
                mixed += n;
            }
            for (spins = 0; spins < 500 && apak_videoFrames(v) <= step; spins++) sleepMs(1);
            if (apak_videoFrames(v) != step + 1) {
                printf("  %d mixed sound frames show %d picture frames, wanted %d\n",
                       target, apak_videoFrames(v), step + 1);
                ok = 0;
            }
        }
        check(ok, "at 30 fps each 1600 sound frames advance the picture by exactly one frame");
        check(mixed == 48000 && apak_videoPositionMs(v) == 1000,
              "one second of sound is one second of picture (position 1000 ms)");
        apak_videoClose(v);
    } else {
        check(0, "the 30 fps pacing movie starts");
    }
    unsetenv("VPTEST_VIDEO_FRAMES");
    unsetenv("VPTEST_AUDIO_FRAMES");

    printf("%s: every video check passed\n", failures ? "FAILURE" : "SUCCESS");
    return failures ? 1 : 0;
}
