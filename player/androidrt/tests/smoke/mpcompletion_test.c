/* mpcompletion_test.c — MediaPlayer.OnCompletionListener.
 *
 * Android calls onCompletion(MediaPlayer) when playback reaches the end of the
 * media. The runtime kept the listener but never fired it, so an app that
 * plays a playlist or leaves a screen when the track ends waited forever.
 * This test drives the real MediaPlayer and VideoView classes with no runner
 * and no device:
 *
 *   - a short WAV prepared through MediaPlayer plays out under the mixer's
 *     clock (WAVMIX_NO_THREAD=1 owns the clock) and one apak_jniPump() tick
 *     calls the app's OnCompletionListener with the player itself;
 *   - the callback fires once, not on every tick; a looping, stopped or
 *     paused player never completes;
 *   - a movie decoded by the test binary as a stand-in ffmpeg (it writes two
 *     frames for the -vf scale=w:h argument and exits) calls onCompletion when
 *     the decoder stops, and a decoder that delivered no frame does not.
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>

#if !defined(_WIN32)
#include <time.h>
#include <unistd.h>
#endif

#include "actbridge.h"
#include "jni.h"
#include "videoplay.h"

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
static int callBool(ApakJObject *self, const char *name) {
    ApakJValue r;
    return call(self, name, "()Z", NULL, &r) == 0 && r.z;
}
static int callInt(ApakJObject *self, const char *name) {
    ApakJValue r;
    return call(self, name, "()I", NULL, &r) == 0 ? (int)r.i : -1;
}
static int setPath(ApakJObject *mp, const char *path) {
    ApakJValue a[1];
    memset(a, 0, sizeof a);
    a[0].l = apak_jniNewString(path);
    return call(mp, "setDataSource", "(Ljava/lang/String;)V", a, NULL);
}

/* An app's MediaPlayer.OnCompletionListener, written in C. */
static int g_completions;
static char g_completionClass[128];

static void t_noop(ApakJCall *c) { (void)c; }

static void t_onCompletion(ApakJCall *c) {
    ApakJObject *mp = (ApakJObject *)c->args[0].l;
    const char *cn = mp ? apak_jniObjectClassName(mp) : NULL;
    g_completions++;
    snprintf(g_completionClass, sizeof g_completionClass, "%s", cn ? cn : "");
}

static const ApakJMethodDef kListener[] = {
    { "<init>", "()V", 0, t_noop },
    { "onCompletion", "(Landroid/media/MediaPlayer;)V", 0, t_onCompletion },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kListenerDef = {
    "com/example/video/Completion", "java/lang/Object", kListener, NULL,
};

/* Mix `frames` 48 kHz frames of whatever is playing, so the sample clock moves. */
static void mixFrames(int frames) {
    int16_t *buf = (int16_t *)calloc((size_t)frames * 2, sizeof(int16_t));
    if (!buf) return;
    apak_wavmixMix(buf, frames);
    free(buf);
}

static void sleepMs(int ms) {
#if !defined(_WIN32)
    struct timespec ts;
    ts.tv_sec = ms / 1000;
    ts.tv_nsec = (long)(ms % 1000) * 1000000L;
    nanosleep(&ts, NULL);
#else
    (void)ms;
#endif
}

/* A 10 ms mono 48 kHz 16-bit WAV: 480 frames, one sine half-cycle per 4 frames
 * is not needed — a constant level is enough for the mixer. */
static void writeWav(const char *path) {
    unsigned char wav[44 + 480 * 2];
    unsigned char *h = wav;
    int i;
    unsigned frameBytes = 480u * 2u;
    memcpy(h, "RIFF", 4);
    h[4] = (unsigned char)((36 + frameBytes) & 0xff);
    h[5] = (unsigned char)(((36 + frameBytes) >> 8) & 0xff);
    h[6] = (unsigned char)(((36 + frameBytes) >> 16) & 0xff);
    h[7] = (unsigned char)(((36 + frameBytes) >> 24) & 0xff);
    memcpy(h + 8, "WAVE", 4);
    memcpy(h + 12, "fmt ", 4);
    h[16] = 16;
    h[17] = h[18] = h[19] = 0;
    h[20] = 1; /* PCM */
    h[21] = 0;
    h[22] = 1; /* mono */
    h[23] = 0;
    h[24] = 0x80; /* 48000 = 0x0000BB80 */
    h[25] = 0xBB;
    h[26] = 0;
    h[27] = 0;
    h[28] = 0x00; /* byte rate 96000 = 0x00017700 */
    h[29] = 0x77;
    h[30] = 0x01;
    h[31] = 0;
    h[32] = 2; /* block align */
    h[33] = 0;
    h[34] = 16; /* bits per sample */
    h[35] = 0;
    memcpy(h + 36, "data", 4);
    h[40] = (unsigned char)(frameBytes & 0xff);
    h[41] = (unsigned char)((frameBytes >> 8) & 0xff);
    h[42] = (unsigned char)((frameBytes >> 16) & 0xff);
    h[43] = (unsigned char)((frameBytes >> 24) & 0xff);
    for (i = 0; i < 480; i++) {
        int v = (int)((i & 4) ? 8000 : -8000);
        wav[44 + i * 2] = (unsigned char)(v & 0xff);
        wav[44 + i * 2 + 1] = (unsigned char)((v >> 8) & 0xff);
    }
    {
        FILE *f = fopen(path, "wb");
        if (f) {
            fwrite(wav, 1, sizeof wav, f);
            fclose(f);
        }
    }
}

#if !defined(_WIN32)
/* Stand in for ffmpeg: read the -vf scale=w:h argument and write two frames of
 * raw RGBA, then exit 0, exactly as the ffmpeg pipe does for a short movie. */
static int emitFrames(int argc, char **argv) {
    int w = 2, h = 2, i, p;
    uint32_t green = 0xFF00FF00u;
    for (i = 1; i + 1 < argc; i++) {
        if (strcmp(argv[i], "-vf") == 0) sscanf(argv[i + 1], "scale=%d:%d", &w, &h);
    }
    if (w < 1 || h < 1 || w > 4096 || h > 4096) return 1;
    for (i = 0; i < 2; i++) {
        for (p = 0; p < w * h; p++) fwrite(&green, sizeof green, 1, stdout);
    }
    fflush(stdout);
    return 0;
}
#endif

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    static char rootBuf[1024], filesBuf[1024], externalBuf[1024], obbBuf[1024], cacheBuf[1024];
    const char *root = getenv("MPCOMPLETION_ROOT");
    char wavPath[1200], self[1024] = {0};
    ApakJObject *listener;

#if !defined(_WIN32)
    if (argc > 1 && strcmp(argv[1], "-nostdin") == 0) {
        int i, probe = 0;
        for (i = 1; i < argc; i++)
            if (strcmp(argv[i], "-hide_banner") == 0) probe = 1;
        if (probe) {
            fputs("  Duration: 00:00:02.50, start: 0.000000, bitrate: 10 kb/s\n", stderr);
            return 0;
        }
        return emitFrames(argc, argv);
    }
#endif

    setvbuf(stdout, NULL, _IONBF, 0);
    putenv((char *)"WAVMIX_NO_THREAD=1");
    if (!root || !*root) root = "mpcompletion-data";
    mkdir(root, 0755);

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
    cfg.packageName = "com.example.video";
    cfg.activityClass = "com.example.video.MainActivity";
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
    apak_jniDefine(&kListenerDef);
    check(apak_jniEnabled(), "the Java environment started", NULL);
    listener = apak_jniNewInstance("com/example/video/Completion");
    check(listener != NULL, "the app's OnCompletionListener exists", NULL);

    snprintf(wavPath, sizeof wavPath, "%s/track.wav", root);
    writeWav(wavPath);

    /* 1. A short track plays out and completes exactly once. */
    {
        ApakJObject *mp = apak_jniNewInstance("android/media/MediaPlayer");
        ApakJValue a[1];
        check(mp != NULL, "a MediaPlayer object is created", NULL);
        if (mp) {
            check(call(mp, "<init>", "()V", NULL, NULL) == 0, "MediaPlayer() constructs", NULL);
            check(setPath(mp, wavPath) == 0, "setDataSource takes the WAV path", NULL);
            memset(a, 0, sizeof a);
            a[0].l = listener;
            check(call(mp, "setOnCompletionListener",
                       "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL) == 0,
                  "setOnCompletionListener is answered", NULL);
            check(call(mp, "prepare", "()V", NULL, NULL) == 0, "prepare() decodes the WAV", NULL);
            g_completions = 0;
            g_completionClass[0] = '\0';
            check(call(mp, "start", "()V", NULL, NULL) == 0 && callBool(mp, "isPlaying"),
                  "start() begins playing the track", NULL);
            mixFrames(120);
            apak_jniPump();
            check(g_completions == 0, "before the end onCompletion is not called", NULL);
            mixFrames(1000); /* past the 480-frame sample */
            apak_jniPump();
            check(g_completions == 1, "when the track plays out onCompletion runs once", NULL);
            check(strcmp(g_completionClass, "android/media/MediaPlayer") == 0,
                  "onCompletion got the player itself", g_completionClass);
            check(!callBool(mp, "isPlaying"), "the player is not playing after completion", NULL);
            apak_jniPump();
            check(g_completions == 1, "a second pump does not call onCompletion again", NULL);

            /* A track that has ended can play again from the start. */
            g_completions = 0;
            check(call(mp, "start", "()V", NULL, NULL) == 0 && callBool(mp, "isPlaying"),
                  "start() after completion plays the track again", NULL);
            mixFrames(1000);
            apak_jniPump();
            check(g_completions == 1, "the second play completes on its own end", NULL);
            check(call(mp, "release", "()V", NULL, NULL) == 0, "release() is answered", NULL);
        }
    }

    /* 2. A looping track never completes, however long it plays. */
    {
        ApakJObject *mp = apak_jniNewInstance("android/media/MediaPlayer");
        ApakJValue a[1];
        if (mp) {
            call(mp, "<init>", "()V", NULL, NULL);
            setPath(mp, wavPath);
            memset(a, 0, sizeof a);
            a[0].l = listener;
            call(mp, "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL);
            call(mp, "prepare", "()V", NULL, NULL);
            memset(a, 0, sizeof a);
            a[0].z = 1;
            call(mp, "setLooping", "(Z)V", a, NULL);
            g_completions = 0;
            call(mp, "start", "()V", NULL, NULL);
            mixFrames(2000);
            apak_jniPump();
            check(g_completions == 0 && callBool(mp, "isPlaying"),
                  "a looping track does not complete and keeps playing", NULL);
            call(mp, "release", "()V", NULL, NULL);
        }
    }

    /* 3. Stopping or pausing before the end is not a completion. */
    {
        ApakJObject *mp = apak_jniNewInstance("android/media/MediaPlayer");
        ApakJValue a[1];
        if (mp) {
            call(mp, "<init>", "()V", NULL, NULL);
            setPath(mp, wavPath);
            memset(a, 0, sizeof a);
            a[0].l = listener;
            call(mp, "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL);
            call(mp, "prepare", "()V", NULL, NULL);
            g_completions = 0;
            call(mp, "start", "()V", NULL, NULL);
            mixFrames(120);
            call(mp, "pause", "()V", NULL, NULL);
            mixFrames(1000);
            apak_jniPump();
            check(g_completions == 0, "a paused track does not complete", NULL);
            call(mp, "start", "()V", NULL, NULL);
            call(mp, "stop", "()V", NULL, NULL);
            apak_jniPump();
            check(g_completions == 0, "a stopped track does not complete", NULL);
            call(mp, "release", "()V", NULL, NULL);
        }
    }

    /* 4. A movie calls onCompletion when its decoder ends after delivering
     * frames — here the test binary stands in for ffmpeg. */
    if (apak_videoSupported()) {
#if !defined(_WIN32)
        ApakJObject *mp;
        if (realpath(argv[0], self) == NULL) snprintf(self, sizeof self, "%s", argv[0]);
        setenv("ANDROIDPAK_FFMPEG", self, 1);
        mp = apak_jniNewInstance("android/media/MediaPlayer");
        if (mp) {
            ApakJValue a[1];
            int spins;
            call(mp, "<init>", "()V", NULL, NULL);
            setPath(mp, "clip.mp4");
            memset(a, 0, sizeof a);
            a[0].l = listener;
            call(mp, "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL);
            call(mp, "prepare", "()V", NULL, NULL);
            {
                ApakJValue rv;
                char buf[64];
                int rc = call(mp, "getDuration", "()I", NULL, &rv);
                snprintf(buf, sizeof buf, "rc=%d value=%d", rc, (int)rv.i);
                check(rc == 0 && rv.i == 2500, "a local movie's duration is probed from ffmpeg", buf);
            }
            g_completions = 0;
            g_completionClass[0] = '\0';
            check(call(mp, "start", "()V", NULL, NULL) == 0, "a movie starts through the decoder", NULL);
            /* Pausing holds both decoders: the movie does not complete and
             * start() resumes it from where it stopped. */
            sleepMs(10);
            check(call(mp, "pause", "()V", NULL, NULL) == 0, "a playing movie pauses", NULL);
            sleepMs(120);
            apak_jniPump();
            check(g_completions == 0, "a paused movie does not complete", NULL);
            check(call(mp, "start", "()V", NULL, NULL) == 0, "start() resumes a paused movie", NULL);
            for (spins = 0; spins < 200 && g_completions == 0; spins++) {
                sleepMs(20);
                apak_jniPump();
            }
            check(g_completions == 1, "when the decoder ends onCompletion runs once", NULL);
            check(strcmp(g_completionClass, "android/media/MediaPlayer") == 0,
                  "the movie's onCompletion got the player itself", g_completionClass);
            check(!callBool(mp, "isPlaying"), "the movie player is not playing after completion", NULL);
            apak_jniPump();
            check(g_completions == 1, "a second pump does not complete the movie again", NULL);

            /* Seek: a playing movie reopens both decoders at the new time and
             * keeps playing; a paused movie moves its position and stays
             * paused; start() then opens at the sought time. */
            call(mp, "reset", "()V", NULL, NULL);
            setPath(mp, "clip.mp4");
            memset(a, 0, sizeof a);
            a[0].l = listener;
            call(mp, "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL);
            call(mp, "prepare", "()V", NULL, NULL);
            call(mp, "start", "()V", NULL, NULL);
            {
                ApakJValue sa[1];
                char buf[64];
                int pos;
                check(callBool(mp, "isPlaying"), "the movie plays before a seek", NULL);
                check(callInt(mp, "getCurrentPosition") == 0, "the position at the start is 0 ms", NULL);
                memset(sa, 0, sizeof sa);
                sa[0].i = 1200;
                check(call(mp, "seekTo", "(I)V", sa, NULL) == 0, "seekTo(1200) is answered", NULL);
                check(callBool(mp, "isPlaying"), "a playing movie keeps playing after seekTo", NULL);
                pos = callInt(mp, "getCurrentPosition");
                snprintf(buf, sizeof buf, "pos=%d", pos);
                check(pos == 1200, "seekTo moves a playing movie to the new position", buf);
                call(mp, "pause", "()V", NULL, NULL);
                memset(sa, 0, sizeof sa);
                sa[0].i = 500;
                call(mp, "seekTo", "(I)V", sa, NULL);
                check(callInt(mp, "getCurrentPosition") == 500 && !callBool(mp, "isPlaying"),
                      "seekTo while paused moves the position and stays paused", NULL);
            }
            g_completions = 0;
            check(call(mp, "start", "()V", NULL, NULL) == 0,
                  "start() after a paused seek opens at the new time", NULL);
            for (spins = 0; spins < 200 && g_completions == 0; spins++) {
                sleepMs(20);
                apak_jniPump();
            }
            check(g_completions == 1, "the seeked movie completes at its end", NULL);

            /* A decoder that exits before delivering a frame is not a movie
             * that finished: no completion is invented for it. */
            setenv("ANDROIDPAK_FFMPEG", "/nonexistent-ffmpeg-for-the-test", 1);
            call(mp, "reset", "()V", NULL, NULL);
            setPath(mp, "clip2.mp4");
            memset(a, 0, sizeof a);
            a[0].l = listener;
            call(mp, "setOnCompletionListener", "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL);
            call(mp, "prepare", "()V", NULL, NULL);
            g_completions = 0;
            call(mp, "start", "()V", NULL, NULL);
            for (spins = 0; spins < 100; spins++) {
                sleepMs(10);
                apak_jniPump();
            }
            check(g_completions == 0, "a decoder that delivered no frame does not complete", NULL);
            call(mp, "release", "()V", NULL, NULL);
        }
#else
        printf("PASS: (video completion needs the Linux decoder path)\n");
#endif
    } else {
        printf("PASS: (no video decoder on this platform; the movie checks did not run)\n");
    }

    remove(wavPath);
    if (failures) {
        printf("FAILED: %d MediaPlayer completion check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: every MediaPlayer completion check passed\n");
    return 0;
}
