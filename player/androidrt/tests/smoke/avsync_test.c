/* avsync_test.c — a movie's picture and sound stay in step.
 *
 * The test binary is also the ffmpeg decoder: run with -nostdin and -vn it
 * writes 2 s of constant 48 kHz stereo s16le sound; without -vn it writes 46
 * frames of raw RGBA. WAVMIX_NO_THREAD is not set, so the mixer's own writer
 * thread paces the sound in real time (silently when the host has no sound
 * device) and the video reader follows its clock.
 *
 * The test polls the picture frame count, and when frame k (PTS k / 30 s)
 * arrives it records the movie's sound position (apak_videoPositionMs) and
 * the wall time. Picture and sound are in step when the sound position at
 * frame k is k / 30 s and stays there for the whole clip: the test checks the
 * mean and largest gap between the two, and that the gap at the end is not
 * larger than at the start. It needs no runner, no device and no ffmpeg.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include "videoplay.h"
#include "wavmix.h"

#define FW 4
#define FH 4
#define FPS 30
#define FRAMES 46
#define AUDIO_LEVEL 4000
#define AUDIO_FRAMES 96000

static int failures;

static void check(int ok, const char *what) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s\n", what);
        failures++;
    }
}

static long long monoNs(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (long long)t.tv_sec * 1000000000LL + t.tv_nsec;
}

static void sleepUs(long us) {
    struct timespec ts;
    if (us <= 0) return;
    ts.tv_sec = us / 1000000;
    ts.tv_nsec = (long)(us % 1000000) * 1000L;
    nanosleep(&ts, NULL);
}

static int envInt(const char *name, int def) {
    const char *s = getenv(name);
    int v = s && *s ? atoi(s) : 0;
    return v > 0 ? v : def;
}

int main(int argc, char **argv) {
    char self[1024] = {0};
    ApakVideo *v;
    char why[200];
    long long startNs = 0, openNs;
    int last = -1, n = 0; /* `last` is the newest frame index seen, frame 0 first */
    double sumAbs = 0.0, maxAbs = 0.0, sumWall = 0.0, maxWallAbs = 0.0;
    double firstSum = 0.0, lastSum = 0.0;
    int firstN = 0, lastN = 0;

    if (argc > 1 && strcmp(argv[1], "-nostdin") == 0) {
        int i, audio = 0;
        for (i = 1; i < argc; i++)
            if (strcmp(argv[i], "-vn") == 0) audio = 1;
        if (audio) {
            int16_t s[2] = {AUDIO_LEVEL, AUDIO_LEVEL};
            int frames = envInt("VPTEST_AUDIO_FRAMES", AUDIO_FRAMES);
            for (i = 0; i < frames; i++) fwrite(s, sizeof s, 1, stdout);
        } else {
            uint32_t green = 0xFF00FF00u;
            int frames = envInt("VPTEST_VIDEO_FRAMES", FRAMES);
            int f;
            for (f = 0; f < frames; f++)
                for (i = 0; i < FW * FH; i++) fwrite(&green, sizeof green, 1, stdout);
        }
        fflush(stdout);
        return 0;
    }
    /* The real mixer writer thread paces the sound (no WAVMIX_NO_THREAD). */
    unsetenv("WAVMIX_NO_THREAD");
    if (realpath(argv[0], self) == NULL) snprintf(self, sizeof self, "%s", argv[0]);
    setenv("ANDROIDPAK_FFMPEG", self, 1);
    setenv("VPTEST_VIDEO_FRAMES", "46", 1);
    setenv("VPTEST_AUDIO_FRAMES", "96000", 1);
    why[0] = '\0';
    v = apak_videoOpen("sync.mp4", FW, FH, FPS, why, sizeof why);
    if (!v) {
        printf("FAIL: %s\n", why[0] ? why : "apak_videoOpen refused");
        printf("FAILURE: every audio/video sync check passed\n");
        return 1;
    }
    openNs = monoNs();
    while (!startNs && monoNs() - openNs < 2000000000LL) {
        if (apak_videoFrames(v) >= 1) {
            startNs = monoNs(); /* frame 0 (PTS 0) is on screen */
            last = 0;
        } else {
            sleepUs(200);
        }
    }
    if (startNs) {
        long long deadline = startNs + 3500000000LL;
        while (last < FRAMES - 1 && monoNs() < deadline) {
            int now = apak_videoFrames(v);
            if (now - 1 > last) {
                long long tNs = monoNs();
                int posMs = apak_videoPositionMs(v);
                while (last < now - 1 && last < FRAMES - 1) {
                    double pts, err, ae, wall, werr;
                    last++;
                    pts = last * 1000.0 / (double)FPS;
                    err = (double)posMs - pts; /* + means the sound is ahead */
                    ae = fabs(err);
                    sumAbs += ae;
                    if (ae > maxAbs) maxAbs = ae;
                    wall = (double)(tNs - startNs) / 1e6;
                    werr = wall - pts; /* + means the picture is late */
                    sumWall += fabs(werr);
                    if (fabs(werr) > maxWallAbs) maxWallAbs = fabs(werr);
                    if (last <= 10) { firstSum += err; firstN++; }
                    if (last > FRAMES - 1 - 10) { lastSum += err; lastN++; }
                    n++;
                }
            } else {
                sleepUs(200);
            }
        }
    }
    apak_videoClose(v);
    unsetenv("VPTEST_VIDEO_FRAMES");
    unsetenv("VPTEST_AUDIO_FRAMES");

    printf("  A/V sync: %d/%d frames, sound-picture gap mean %.1f ms max %.1f ms, "
           "first-10 mean %.1f ms, last-10 mean %.1f ms, wall offset mean %.1f ms max %.1f ms\n",
           n, FRAMES - 1, n ? sumAbs / n : -1.0, maxAbs,
           firstN ? firstSum / firstN : 0.0, lastN ? lastSum / lastN : 0.0,
           n ? sumWall / n : -1.0, maxWallAbs);
    check(startNs != 0 && n == FRAMES - 1, "every frame of the movie arrived within the clip time");
    check(n > 0 && sumAbs / n <= 4.0, "the sound stays within 4 ms of the picture on average");
    check(n > 0 && maxAbs <= 12.0, "no picture frame is more than 12 ms away from its sound");
    check(firstN > 0 && lastN > 0 && fabs(lastSum / lastN - firstSum / firstN) <= 4.0,
          "the picture does not drift away from the sound from start to end");

    printf("%s: every audio/video sync check passed\n", failures ? "FAILURE" : "SUCCESS");
    return failures ? 1 : 0;
}
