/* videoview_test.c — VideoView and MediaPlayer's video listeners.
 *
 * Android apps play a video through android.widget.VideoView or
 * android.media.MediaPlayer. This test drives both with no runner and no
 * device: VideoView is a real class forwarding to its MediaPlayer, its
 * OnPreparedListener hears the prepared video, a YouTube page URL given to
 * setDataSource/setVideoURI is recognised as video, and pause/stop keep the
 * player's state. The last section lets the test binary stand in for ffmpeg
 * (run with -nostdin it writes one picture frame or the movie's s16le sound)
 * and mixes with WAVMIX_NO_THREAD=1: MediaPlayer.start() opens the sound track
 * into the mixer feed, so the mix hears it, pause silences it, start resumes
 * it and setVolume(0,0) silences it again.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "jni.h"
#include "wavmix.h"
#include "fixture_mp3.h"

#include "actbridge.h"
extern void androidrt_activity_drawFrame(void);
extern uint32_t *androidrt_canvas_pixels(int *w, int *h);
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

static double rmsOf(const int16_t *mix, int frames) {
    double sum = 0.0;
    int i;
    for (i = 0; i < frames * APAK_WAVMIX_CHANNELS; i++) sum += (double)mix[i] * (double)mix[i];
    return sqrt(sum / (double)(frames * APAK_WAVMIX_CHANNELS));
}

static void sleepMs(int ms) {
    struct timespec ts;
    ts.tv_sec = ms / 1000;
    ts.tv_nsec = (long)(ms % 1000) * 1000000L;
    nanosleep(&ts, NULL);
}

/* A minimal 48 kHz stereo 16-bit PCM WAV: `frames` frames at level 4000. */
static int writeToneWav(const char *path, int frames, int rate) {
    unsigned char h[44];
    FILE *f = fopen(path, "wb");
    unsigned int data = (unsigned int)frames * 4u, riff = 36u + data, i;
    int16_t s[2] = {4000, 4000};
    if (!f) return 0;
    memset(h, 0, sizeof h);
    memcpy(h, "RIFF", 4);
    h[4] = (unsigned char)riff; h[5] = (unsigned char)(riff >> 8);
    h[6] = (unsigned char)(riff >> 16); h[7] = (unsigned char)(riff >> 24);
    memcpy(h + 8, "WAVEfmt ", 8);
    h[16] = 16; h[20] = 1; h[22] = 2; /* fmt size, PCM, stereo */
    h[24] = (unsigned char)rate; h[25] = (unsigned char)(rate >> 8);
    h[26] = (unsigned char)(rate >> 16); h[27] = (unsigned char)(rate >> 24);
    h[28] = (unsigned char)(rate * 4); h[29] = (unsigned char)((rate * 4) >> 8);
    h[30] = (unsigned char)((rate * 4) >> 16); h[31] = (unsigned char)((rate * 4) >> 24);
    h[32] = 4; h[34] = 16; /* block align, bits per sample */
    memcpy(h + 36, "data", 4);
    h[40] = (unsigned char)data; h[41] = (unsigned char)(data >> 8);
    h[42] = (unsigned char)(data >> 16); h[43] = (unsigned char)(data >> 24);
    fwrite(h, 1, sizeof h, f);
    for (i = 0; i < (unsigned int)frames; i++) fwrite(s, sizeof s, 1, f);
    fclose(f);
    return 1;
}

/* An app's MediaPlayer.OnPreparedListener, written in C. */
static int g_prepared;
static char g_preparedClass[128];

static void t_noop(ApakJCall *c) { (void)c; }

static void t_onPrepared(ApakJCall *c) {
    ApakJObject *mp = (ApakJObject *)c->args[0].l;
    const char *cn = mp ? apak_jniObjectClassName(mp) : NULL;
    g_prepared++;
    snprintf(g_preparedClass, sizeof g_preparedClass, "%s", cn ? cn : "");
}

static const ApakJMethodDef kPrepared[] = {
    { "<init>", "()V", 0, t_noop },
    { "onPrepared", "(Landroid/media/MediaPlayer;)V", 0, t_onPrepared },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kPreparedDef = {
    "com/example/video/Prepared", "java/lang/Object", kPrepared, NULL,
};

/* An app's MediaPlayer.OnCompletionListener, written in C. */
static int g_completed;
static char g_completedClass[128];

static void t_onCompletion(ApakJCall *c) {
    ApakJObject *mp = (ApakJObject *)c->args[0].l;
    const char *cn = mp ? apak_jniObjectClassName(mp) : NULL;
    g_completed++;
    snprintf(g_completedClass, sizeof g_completedClass, "%s", cn ? cn : "");
}

static const ApakJMethodDef kCompleted[] = {
    { "<init>", "()V", 0, t_noop },
    { "onCompletion", "(Landroid/media/MediaPlayer;)V", 0, t_onCompletion },
    { NULL, NULL, 0, NULL },
};
static const ApakJClassDef kCompletedDef = {
    "com/example/video/Completed", "java/lang/Object", kCompleted, NULL,
};

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    static char rootBuf[1024], filesBuf[1024], externalBuf[1024], obbBuf[1024], cacheBuf[1024];
    const char *root = getenv("JNISERVICES_ROOT");
    ApakJObject *ctx, *vv, *mp, *listener, *uri;
    ApakJValue a[2], r;

    /* Stand in for ffmpeg when MediaPlayer opens a movie: the probe prints a
     * Duration line, the sound child (-vn) writes constant stereo s16le and
     * the picture child writes one frame at the scale it was asked for. */
    if (argc > 1 && strcmp(argv[1], "-nostdin") == 0) {
        int i, audio = 0, probe = 0;
        for (i = 1; i < argc; i++) {
            if (strcmp(argv[i], "-vn") == 0) audio = 1;
            if (strcmp(argv[i], "-hide_banner") == 0) probe = 1;
        }
        if (probe) {
            const char *source = "";
            for (i = 1; i + 1 < argc; i++)
                if (strcmp(argv[i], "-i") == 0) source = argv[i + 1];
            /* A missing file and a stream page have no readable Duration. */
            if (strstr(source, "no-such") || strstr(source, "youtube.com")) return 1;
            fputs("  Duration: 00:00:02.50, start: 0.000000, bitrate: 10 kb/s\n", stderr);
            return 0;
        }
        if (audio) {
            /* A seeked sound child (-ss) answers a lower level, so the test
             * can tell the restarted decoder from the old one. */
            int16_t level = 4000;
            int16_t s[2];
            int aframes = 60000;
            const char *envFrames = getenv("VVTEST_AUDIO_FRAMES");
            if (envFrames && *envFrames && atoi(envFrames) > 0) aframes = atoi(envFrames);
            for (i = 1; i < argc; i++)
                if (strcmp(argv[i], "-ss") == 0) level = 2000;
            s[0] = s[1] = level;
            for (i = 0; i < aframes; i++) fwrite(s, sizeof s, 1, stdout);
        } else {
            int sw = 320, sh = 240;
            uint32_t green = 0xFF00FF00u; /* RGBA 0,255,0,255 */
            uint32_t pixel = green;
            for (i = 1; i < argc; i++) {
                if (strncmp(argv[i], "scale=", 6) == 0) sscanf(argv[i] + 6, "%d:%d", &sw, &sh);
                if (strcmp(argv[i], "-ss") == 0) pixel = 0xFFFF0000u; /* blue: seeked */
            }
            for (i = 0; i < sw * sh; i++) fwrite(&pixel, sizeof pixel, 1, stdout);
        }
        fflush(stdout);
        return 0;
    }
    setvbuf(stdout, NULL, _IONBF, 0);
    /* The test owns the mixer clock, so it pulls the feed itself. */
    putenv((char *)"WAVMIX_NO_THREAD=1");
    if (!root || !*root) root = "videoview-data";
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

    apak_jniInit(&cfg);
    apak_jniDefine(&kPreparedDef);
    apak_jniDefine(&kCompletedDef);
    check(apak_jniEnabled(), "the Java environment started", NULL);
    check(apak_jniFindClass("android/widget/VideoView") != NULL, "android.widget.VideoView exists", NULL);
    check(apak_jniFindClass("android/media/MediaPlayer") != NULL, "android.media.MediaPlayer exists", NULL);

    ctx = apak_jniNewInstance("android/content/Context");
    listener = apak_jniNewInstance("com/example/video/Prepared");
    check(ctx != NULL && listener != NULL, "a Context and the app's listener exist", NULL);

    /* 1. VideoView(Context): its OnPreparedListener hears setVideoPath. */
    vv = apak_jniNewInstance("android/widget/VideoView");
    check(vv != NULL, "a VideoView object is created", NULL);
    if (vv) {
        memset(a, 0, sizeof a);
        a[0].l = ctx;
        check(call(vv, "<init>", "(Landroid/content/Context;)V", a, NULL) == 0,
              "VideoView(Context) constructs", NULL);
        memset(a, 0, sizeof a);
        a[0].l = listener;
        check(call(vv, "setOnPreparedListener",
                   "(Landroid/media/MediaPlayer$OnPreparedListener;)V", a, NULL) == 0,
              "setOnPreparedListener is answered", NULL);
        g_prepared = 0;
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("/tmp/no-such-video.mp4");
        check(call(vv, "setVideoPath", "(Ljava/lang/String;)V", a, NULL) == 0,
              "setVideoPath is answered", NULL);
        check(g_prepared == 1, "VideoView prepared the path and called onPrepared", NULL);
        check(strcmp(g_preparedClass, "android/media/MediaPlayer") == 0,
              "onPrepared got the VideoView's MediaPlayer", g_preparedClass);
        {
            char buf[64];
            int rc = call(vv, "getDuration", "()I", NULL, &r);
            snprintf(buf, sizeof buf, "rc=%d value=%d", rc, (int)r.i);
            check(rc == 0 && r.i == -1,
                  "getDuration of a video with no readable Duration answers -1", buf);
        }
        check(call(vv, "isPlaying", "()Z", NULL, &r) == 0 && !r.z,
              "a VideoView that has not started is not playing", NULL);
        check(call(vv, "canPause", "()Z", NULL, &r) == 0 && r.z,
              "canPause is true", NULL);
        check(call(vv, "pause", "()V", NULL, NULL) == 0, "pause is answered", NULL);
        check(call(vv, "stopPlayback", "()V", NULL, NULL) == 0, "stopPlayback is answered", NULL);

        /* A Uri source goes through the same path. */
        memset(a, 0, sizeof a);
        memset(&r, 0, sizeof r);
        a[0].l = apak_jniNewString("https://www.youtube.com/watch?v=abc123");
        if (apak_jniCallStaticMethod(NULL, "android/net/Uri", "parse",
                                     "(Ljava/lang/String;)Landroid/net/Uri;", a, &r) == 0)
            uri = (ApakJObject *)r.l;
        else
            uri = NULL;
        if (uri) {
            g_prepared = 0;
            memset(a, 0, sizeof a);
            a[0].l = uri;
            check(call(vv, "setVideoURI", "(Landroid/net/Uri;)V", a, NULL) == 0,
                  "VideoView.setVideoURI(Uri) is answered", NULL);
            check(g_prepared == 1, "a YouTube URI prepared and called onPrepared", NULL);
        } else {
            check(0, "Uri.parse answered a Uri", NULL);
        }
    }

    /* 2. MediaPlayer.prepareAsync with a YouTube page URL fires the prepared
     * listener: the URL is recognised as video, not as an unreadable sound. */
    mp = apak_jniNewInstance("android/media/MediaPlayer");
    check(mp != NULL, "a MediaPlayer object is created", NULL);
    if (mp) {
        memset(a, 0, sizeof a);
        check(call(mp, "<init>", "()V", a, NULL) == 0, "MediaPlayer() constructs", NULL);
        memset(a, 0, sizeof a);
        a[0].l = listener;
        check(call(mp, "setOnPreparedListener",
                   "(Landroid/media/MediaPlayer$OnPreparedListener;)V", a, NULL) == 0,
              "MediaPlayer.setOnPreparedListener is answered", NULL);
        memset(a, 0, sizeof a);
        a[0].l = apak_jniNewString("https://www.youtube.com/watch?v=abc123");
        check(call(mp, "setDataSource", "(Ljava/lang/String;)V", a, NULL) == 0,
              "setDataSource accepts a YouTube URL", NULL);
        g_prepared = 0;
        check(call(mp, "prepareAsync", "()V", NULL, NULL) == 0 &&
                  g_prepared == 1,
              "prepareAsync recognises the YouTube URL as video and calls onPrepared", NULL);
        {
            char buf[64];
            int rc = call(mp, "getDuration", "()I", NULL, &r);
            snprintf(buf, sizeof buf, "rc=%d value=%d", rc, (int)r.i);
            check(rc == 0 && r.i == -1,
                  "the prepared video reports its duration as unknown", buf);
        }
        check(call(mp, "release", "()V", NULL, NULL) == 0, "release is answered", NULL);
    }

    /* 3. A movie's sound track plays beside its picture. MediaPlayer.start()
     * opens the ffmpeg picture child and the sound child; the sound lands in
     * the mixer feed, so mixing hears it. pause() silences the feed and stops
     * the position, start() resumes both, and setVolume(0,0) silences it. */
    {
        char self[1024] = {0};
        int16_t mix[1024 * 2];
        ApakJObject *movie = apak_jniNewInstance("android/media/MediaPlayer");
        if (realpath(argv[0], self) == NULL) snprintf(self, sizeof self, "%s", argv[0]);
        setenv("ANDROIDPAK_FFMPEG", self, 1);
        if (movie) {
            double level = 0.0;
            int spins, pos;
            memset(a, 0, sizeof a);
            check(call(movie, "<init>", "()V", a, NULL) == 0, "a movie's MediaPlayer constructs", NULL);
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewString("movie.mp4");
            check(call(movie, "setDataSource", "(Ljava/lang/String;)V", a, NULL) == 0,
                  "setDataSource accepts a movie path", NULL);
            check(call(movie, "prepare", "()V", NULL, NULL) == 0, "prepare accepts a movie", NULL);
            {
                char buf[64];
                int rc = call(movie, "getDuration", "()I", NULL, &r);
                snprintf(buf, sizeof buf, "rc=%d value=%d", rc, (int)r.i);
                check(rc == 0 && r.i == 2500,
                      "a prepared movie probes its duration from ffmpeg (2500 ms)", buf);
            }
            check(call(movie, "start", "()V", NULL, NULL) == 0, "start plays the movie", NULL);
            check(call(movie, "isPlaying", "()Z", NULL, &r) == 0 && r.z,
                  "a playing movie reports isPlaying (picture and sound decoders running)", NULL);
            for (spins = 0; spins < 200 && level < 1000.0; spins++) {
                apak_wavmixMix(mix, 1024);
                level = rmsOf(mix, 1024);
                if (level < 1000.0) sleepMs(5);
            }
            {
                char buf[64];
                snprintf(buf, sizeof buf, "RMS %.0f", level);
                check(level > 1000.0, "the movie's sound track is audible in the mixer beside its picture", buf);
            }
            check(call(movie, "getCurrentPosition", "()I", NULL, &r) == 0 && (int)r.i > 0,
                  "the movie's position advances with its sound", NULL);
            check(call(movie, "pause", "()V", NULL, NULL) == 0, "pause is answered for a movie", NULL);
            check(call(movie, "isPlaying", "()Z", NULL, &r) == 0 && !r.z,
                  "a paused movie is not playing", NULL);
            call(movie, "getCurrentPosition", "()I", NULL, &r);
            pos = (int)r.i;
            level = 1.0;
            for (spins = 0; spins < 10; spins++) {
                apak_wavmixMix(mix, 1024);
                level = rmsOf(mix, 1024);
                if (level < 1.0) break;
                sleepMs(5);
            }
            check(level < 1.0, "a paused movie's sound track is silent in the mixer", NULL);
            call(movie, "getCurrentPosition", "()I", NULL, &r);
            check((int)r.i == pos, "a paused movie's position does not advance", NULL);
            /* Seek while paused: the decoder opens paused, publishes the frame
             * at the new position (blue in the fake decoder), and the View
             * draw pass shows it before playback resumes. */
            {
                char buf[96];
                uint32_t *fb = NULL;
                int fbw = 0, fbh = 0, seekOk = 0;
                memset(a, 0, sizeof a);
                a[0].i = 400;
                check(call(movie, "seekTo", "(I)V", a, NULL) == 0,
                      "seekTo is answered for a paused movie", NULL);
                call(movie, "getCurrentPosition", "()I", NULL, &r);
                snprintf(buf, sizeof buf, "pos=%d", (int)r.i);
                check((int)r.i >= 400 && (int)r.i < 500,
                      "a paused movie reports the sought position", buf);
                check(call(movie, "isPlaying", "()Z", NULL, &r) == 0 && !r.z,
                      "a sought paused movie stays paused", NULL);
                for (spins = 0; spins < 100 && !seekOk; spins++) {
                    androidrt_activity_drawFrame();
                    fb = androidrt_canvas_pixels(&fbw, &fbh);
                    if (fb && fb[0] == 0xFFFF0000u) seekOk = 1;
                    else sleepMs(5);
                }
                check(seekOk, "seekTo on a paused movie shows the picture frame at the new position", NULL);
            }
            check(call(movie, "start", "()V", NULL, NULL) == 0, "start resumes a paused movie", NULL);
            check(call(movie, "isPlaying", "()Z", NULL, &r) == 0 && r.z,
                  "a resumed movie is playing again", NULL);
            level = 0.0;
            for (spins = 0; spins < 200 && level < 1000.0; spins++) {
                apak_wavmixMix(mix, 1024);
                level = rmsOf(mix, 1024);
                if (level < 1000.0) sleepMs(5);
            }
            {
                char buf[64];
                snprintf(buf, sizeof buf, "RMS %.0f", level);
                check(level > 1000.0, "a resumed movie's sound is audible in the mixer again", buf);
            }
            {
                char buf[96];
                memset(a, 0, sizeof a);
                a[0].i = 1000;
                check(call(movie, "seekTo", "(I)V", a, NULL) == 0,
                      "seekTo is answered for a playing movie", NULL);
                call(movie, "getCurrentPosition", "()I", NULL, &r);
                snprintf(buf, sizeof buf, "pos=%d", (int)r.i);
                check((int)r.i >= 1000 && (int)r.i < 1100,
                      "seekTo restarts the movie at the requested position", buf);
                check(call(movie, "isPlaying", "()Z", NULL, &r) == 0 && r.z,
                      "a sought movie keeps playing", NULL);
                level = 0.0;
                for (spins = 0; spins < 200 && level < 500.0; spins++) {
                    apak_wavmixMix(mix, 1024);
                    level = rmsOf(mix, 1024);
                    if (level < 500.0) sleepMs(5);
                }
                snprintf(buf, sizeof buf, "RMS %.0f", level);
                check(level > 1500.0 && level < 2500.0,
                      "seekTo restarts the movie's sound decoder at the requested position", buf);
                for (spins = 0; spins < 200 && (int)r.i < 1100; spins++) {
                    apak_wavmixMix(mix, 1024);
                    call(movie, "getCurrentPosition", "()I", NULL, &r);
                    if ((int)r.i < 1100) sleepMs(2);
                }
                snprintf(buf, sizeof buf, "pos=%d", (int)r.i);
                check((int)r.i >= 1100, "the sought movie's position advances from the new start", buf);
            }
            memset(a, 0, sizeof a);
            a[0].f = 0.0f;
            a[1].f = 0.0f;
            call(movie, "setVolume", "(FF)V", a, NULL);
            sleepMs(30);
            level = 1.0;
            for (spins = 0; spins < 10; spins++) {
                apak_wavmixMix(mix, 1024);
                level = rmsOf(mix, 1024);
                if (level < 1.0) break;
                sleepMs(5);
            }
            check(level < 1.0, "setVolume(0, 0) silences the movie's sound in the mixer", NULL);
            call(movie, "stop", "()V", NULL, NULL);
            call(movie, "release", "()V", NULL, NULL);
        } else {
            check(0, "a movie's MediaPlayer is created", NULL);
        }
    }

    /* 4. A movie that plays out fires OnCompletionListener.onCompletion(this)
     * once on the main loop pump, leaves the playing state, and start() plays
     * it again from the beginning. */
    {
        char self[1024] = {0};
        int16_t mix[1024 * 2];
        ApakJObject *movie = apak_jniNewInstance("android/media/MediaPlayer");
        ApakJObject *cl = apak_jniNewInstance("com/example/video/Completed");
        if (realpath(argv[0], self) == NULL) snprintf(self, sizeof self, "%s", argv[0]);
        setenv("ANDROIDPAK_FFMPEG", self, 1);
        setenv("VVTEST_AUDIO_FRAMES", "4800", 1); /* 100 ms of sound: ends on its own */
        if (movie && cl) {
            int spins;
            double level;
            memset(a, 0, sizeof a);
            check(call(movie, "<init>", "()V", a, NULL) == 0,
                  "a short movie's MediaPlayer constructs", NULL);
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewString("movie.mp4");
            call(movie, "setDataSource", "(Ljava/lang/String;)V", a, NULL);
            call(movie, "prepare", "()V", NULL, NULL);
            memset(a, 0, sizeof a);
            a[0].l = cl;
            check(call(movie, "setOnCompletionListener",
                       "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL) == 0,
                  "setOnCompletionListener is answered", NULL);
            g_completed = 0;
            g_completedClass[0] = '\0';
            check(call(movie, "start", "()V", NULL, NULL) == 0, "the short movie starts", NULL);
            for (spins = 0; spins < 400 && g_completed == 0; spins++) {
                apak_wavmixMix(mix, 1024);
                apak_jniPump();
                if (g_completed == 0) sleepMs(2);
            }
            {
                char buf[96];
                snprintf(buf, sizeof buf, "fired %d time(s)", g_completed);
                check(g_completed == 1, "onCompletion fires once when the movie plays out", buf);
                check(strcmp(g_completedClass, "android/media/MediaPlayer") == 0,
                      "onCompletion got the movie's MediaPlayer", g_completedClass);
            }
            check(call(movie, "isPlaying", "()Z", NULL, &r) == 0 && !r.z,
                  "a finished movie is not playing", NULL);
            apak_wavmixMix(mix, 1024);
            apak_jniPump();
            check(g_completed == 1, "a finished movie does not fire onCompletion again", NULL);
            check(call(movie, "start", "()V", NULL, NULL) == 0,
                  "start plays a finished movie again", NULL);
            check(call(movie, "isPlaying", "()Z", NULL, &r) == 0 && r.z,
                  "a restarted movie is playing", NULL);
            call(movie, "getCurrentPosition", "()I", NULL, &r);
            {
                char buf[64];
                snprintf(buf, sizeof buf, "pos=%d", (int)r.i);
                check((int)r.i >= 0 && (int)r.i < 50,
                      "a restarted movie begins from the start", buf);
            }
            level = 0.0;
            for (spins = 0; spins < 200 && level < 1000.0; spins++) {
                apak_wavmixMix(mix, 1024);
                level = rmsOf(mix, 1024);
                if (level < 1000.0) sleepMs(5);
            }
            {
                char buf[64];
                snprintf(buf, sizeof buf, "RMS %.0f", level);
                check(level > 1000.0, "a restarted movie's sound is audible again", buf);
            }
            call(movie, "stop", "()V", NULL, NULL);
            call(movie, "release", "()V", NULL, NULL);
        } else {
            check(0, "a short movie and its completion listener are created", NULL);
        }
        unsetenv("VVTEST_AUDIO_FRAMES");
    }

    /* 5. Music (a decoded WAV track) fires onCompletion at its end too; pause
     * is not an end, resume continues where it stopped, and start() after the
     * end plays it again from the beginning. */
    {
        const char *wavPath = "videoview_tone_test.wav";
        ApakJObject *music = apak_jniNewInstance("android/media/MediaPlayer");
        ApakJObject *cl = apak_jniNewInstance("com/example/video/Completed");
        int16_t mix[1024 * 2];
        if (music && cl && writeToneWav(wavPath, 4800, 48000)) {
            int spins;
            memset(a, 0, sizeof a);
            check(call(music, "<init>", "()V", a, NULL) == 0,
                  "a music MediaPlayer constructs", NULL);
            memset(a, 0, sizeof a);
            a[0].l = apak_jniNewString(wavPath);
            check(call(music, "setDataSource", "(Ljava/lang/String;)V", a, NULL) == 0,
                  "setDataSource accepts a WAV track", NULL);
            check(call(music, "prepare", "()V", NULL, NULL) == 0,
                  "prepare decodes the WAV track", NULL);
            check(call(music, "getDuration", "()I", NULL, &r) == 0 && (int)r.i == 100,
                  "the WAV track reports its 100 ms duration", NULL);
            memset(a, 0, sizeof a);
            a[0].l = cl;
            check(call(music, "setOnCompletionListener",
                       "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL) == 0,
                  "a music completion listener is stored", NULL);
            /* Seek before start: the position reports the sought time, then
             * seek back to the start so the flow below is unchanged. */
            memset(a, 0, sizeof a);
            a[0].i = 40;
            check(call(music, "seekTo", "(I)V", a, NULL) == 0,
                  "seekTo is answered for an unstarted music track", NULL);
            check(call(music, "getCurrentPosition", "()I", NULL, &r) == 0 && (int)r.i == 40,
                  "an unstarted music track reports the sought position", NULL);
            a[0].i = 0;
            call(music, "seekTo", "(I)V", a, NULL);
            g_completed = 0;
            g_completedClass[0] = '\0';
            check(call(music, "start", "()V", NULL, NULL) == 0, "the music track starts", NULL);
            check(call(music, "isPlaying", "()Z", NULL, &r) == 0 && r.z,
                  "the music track reports playing", NULL);
            for (spins = 0; spins < 20; spins++) {
                apak_wavmixMix(mix, 1024);
                apak_jniPump();
            }
            {
                char buf[96];
                snprintf(buf, sizeof buf, "fired %d time(s)", g_completed);
                check(g_completed == 1, "music fires onCompletion once at its end", buf);
                check(strcmp(g_completedClass, "android/media/MediaPlayer") == 0,
                      "music onCompletion got the MediaPlayer", g_completedClass);
            }
            check(call(music, "isPlaying", "()Z", NULL, &r) == 0 && !r.z,
                  "a finished music track is not playing", NULL);
            check(call(music, "getCurrentPosition", "()I", NULL, &r) == 0 && (int)r.i == 100,
                  "a finished music track reports its length as the position", NULL);
            check(call(music, "start", "()V", NULL, NULL) == 0,
                  "start plays a finished music track again", NULL);
            call(music, "getCurrentPosition", "()I", NULL, &r);
            check((int)r.i == 0, "a restarted music track begins from the start", NULL);
            apak_wavmixMix(mix, 1024); /* play part of the track */
            check(call(music, "pause", "()V", NULL, NULL) == 0, "pause is answered for music", NULL);
            for (spins = 0; spins < 10; spins++) {
                apak_wavmixMix(mix, 1024);
                apak_jniPump();
                sleepMs(2);
            }
            check(g_completed == 1, "a paused music track does not fire onCompletion", NULL);
            check(call(music, "start", "()V", NULL, NULL) == 0,
                  "start resumes a paused music track", NULL);
            check(call(music, "isPlaying", "()Z", NULL, &r) == 0 && r.z,
                  "the resumed music track is playing", NULL);
            call(music, "getCurrentPosition", "()I", NULL, &r);
            check((int)r.i >= 20 && (int)r.i < 100,
                  "a resumed music track continues where it paused", NULL);
            for (spins = 0; spins < 20; spins++) {
                apak_wavmixMix(mix, 1024);
                apak_jniPump();
            }
            check(g_completed == 2, "the resumed music track fires onCompletion at its end", NULL);
            /* Seek after the end: the position reports the sought time. */
            memset(a, 0, sizeof a);
            a[0].i = 30;
            check(call(music, "seekTo", "(I)V", a, NULL) == 0,
                  "seekTo is answered for a finished music track", NULL);
            check(call(music, "getCurrentPosition", "()I", NULL, &r) == 0 && (int)r.i == 30,
                  "a finished music track reports the sought position", NULL);
            call(music, "stop", "()V", NULL, NULL);
            call(music, "release", "()V", NULL, NULL);
            remove(wavPath);
        } else {
            check(0, "a WAV track, its player and listener are created", NULL);
        }
    }

    /* 6. Looped music never fires onCompletion, and completion works for an
     * MP3 track too (fixture_mp3.h is a real 0.5 s MP3 stream). */
    {
        const char *wavPath = "videoview_loop_test.wav";
        const char *mp3Path = "videoview_tone_test.mp3";
        int16_t mix[1024 * 2];
        if (writeToneWav(wavPath, 4800, 48000)) {
            ApakJObject *loop = apak_jniNewInstance("android/media/MediaPlayer");
            ApakJObject *cl = apak_jniNewInstance("com/example/video/Completed");
            int spins;
            if (loop && cl) {
                memset(a, 0, sizeof a);
                check(call(loop, "<init>", "()V", a, NULL) == 0,
                      "a looped music MediaPlayer constructs", NULL);
                memset(a, 0, sizeof a);
                a[0].l = apak_jniNewString(wavPath);
                call(loop, "setDataSource", "(Ljava/lang/String;)V", a, NULL);
                memset(a, 0, sizeof a);
                a[0].l = cl;
                call(loop, "setOnCompletionListener",
                     "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL);
                memset(a, 0, sizeof a);
                a[0].i = 1;
                call(loop, "setLooping", "(Z)V", a, NULL);
                call(loop, "prepare", "()V", NULL, NULL);
                g_completed = 0;
                g_completedClass[0] = '\0';
                call(loop, "start", "()V", NULL, NULL);
                /* 60 x 1024 frames = 1.28 s: over twelve 100 ms track lengths. */
                for (spins = 0; spins < 60; spins++) {
                    apak_wavmixMix(mix, 1024);
                    apak_jniPump();
                }
                check(g_completed == 0,
                      "looped music does not fire onCompletion after several track lengths", NULL);
                call(loop, "isPlaying", "()Z", NULL, &r);
                check(r.z != 0,
                      "looped music is still playing after several track lengths", NULL);
                call(loop, "stop", "()V", NULL, NULL);
                call(loop, "release", "()V", NULL, NULL);
            } else {
                check(0, "a looped music player and listener are created", NULL);
            }
            remove(wavPath);
        } else {
            check(0, "a WAV track for the loop check is created", NULL);
        }

        {
            FILE *f = fopen(mp3Path, "wb");
            if (f) {
                fwrite(kFixtureMp3, 1, kFixtureMp3Len, f);
                fclose(f);
            }
        }
        {
            ApakJObject *mp3 = apak_jniNewInstance("android/media/MediaPlayer");
            ApakJObject *cl = apak_jniNewInstance("com/example/video/Completed");
            FILE *checkFile = fopen(mp3Path, "rb");
            int spins;
            if (checkFile) fclose(checkFile);
            if (mp3 && cl && checkFile) {
                memset(a, 0, sizeof a);
                call(mp3, "<init>", "()V", a, NULL);
                memset(a, 0, sizeof a);
                a[0].l = apak_jniNewString(mp3Path);
                check(call(mp3, "setDataSource", "(Ljava/lang/String;)V", a, NULL) == 0,
                      "setDataSource accepts an MP3 track", NULL);
                memset(a, 0, sizeof a);
                a[0].l = cl;
                call(mp3, "setOnCompletionListener",
                     "(Landroid/media/MediaPlayer$OnCompletionListener;)V", a, NULL);
                check(call(mp3, "prepare", "()V", NULL, NULL) == 0,
                      "prepare decodes the MP3 track", NULL);
                call(mp3, "getDuration", "()I", NULL, &r);
                check((int)r.i > 0 && (int)r.i < 2000,
                      "the MP3 track reports a positive duration", NULL);
                g_completed = 0;
                g_completedClass[0] = '\0';
                call(mp3, "start", "()V", NULL, NULL);
                /* 60 x 1024 frames = 1.28 s: enough for the 0.5 s MP3. */
                for (spins = 0; spins < 60; spins++) {
                    apak_wavmixMix(mix, 1024);
                    apak_jniPump();
                }
                check(g_completed == 1,
                      "an MP3 track fires onCompletion once at its end", NULL);
                call(mp3, "isPlaying", "()Z", NULL, &r);
                check(r.z == 0, "a finished MP3 track is not playing", NULL);
                call(mp3, "stop", "()V", NULL, NULL);
                call(mp3, "release", "()V", NULL, NULL);
                remove(mp3Path);
            } else {
                check(0, "an MP3 track, its player and listener are created", NULL);
                remove(mp3Path);
            }
        }
    }

    if (failures == 0) printf("SUCCESS: every VideoView check passed\n");
    else printf("FAILED: %d VideoView check(s)\n", failures);
    return failures == 0 ? 0 : 1;
}
