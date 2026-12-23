/* videoview_test.c — VideoView and MediaPlayer's video listeners.
 *
 * Android apps play a video through android.widget.VideoView or
 * android.media.MediaPlayer. This test drives both with no runner and no
 * device: VideoView is a real class forwarding to its MediaPlayer, its
 * OnPreparedListener hears the prepared video, a YouTube page URL given to
 * setDataSource/setVideoURI is recognised as video, and pause/stop keep the
 * player's state. No decoder is started here: prepare() only records the
 * video, as AndroidRT opens ffmpeg on start().
 */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "jni.h"

#include "actbridge.h"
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

int main(void) {
    static ApakJniConfig cfg;
    static char rootBuf[1024], filesBuf[1024], externalBuf[1024], obbBuf[1024], cacheBuf[1024];
    const char *root = getenv("JNISERVICES_ROOT");
    ApakJObject *ctx, *vv, *mp, *listener, *uri;
    ApakJValue a[2], r;

    setvbuf(stdout, NULL, _IONBF, 0);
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
                  "getDuration of a prepared video answers -1 (unknown) until probed", buf);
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

    if (failures == 0) printf("SUCCESS: every VideoView check passed\n");
    else printf("FAILED: %d VideoView check(s)\n", failures);
    return failures == 0 ? 0 : 1;
}
