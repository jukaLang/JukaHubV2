/* java_game_test.c - the Java tier's game loop, SurfaceView and input.
 *
 * The fixture (mkdex_game.py) is a real classes.dex whose Activity builds a
 * custom View, registers a SurfaceHolder.Callback, posts a Choreographer
 * frame callback and starts a Thread subclass. This test loads and binds it
 * exactly as the runner does, then drives the same entry points the runner's
 * frame loop uses:
 *
 *   androidrt_activity_drawFrame()      -> onDraw and surfaceCreated/Changed
 *   androidrt_activity_pumpFrameNow()   -> Choreographer.doFrame, lockCanvas,
 *                                          unlockCanvasAndPost
 *   android_inputQueueCreate() + android_inputInject*()
 *   androidrt_activity_pumpInput()      -> View.onTouchEvent, Activity.onKeyDown
 *
 * and reads every counter back through the Java environment.
 */
#define _GNU_SOURCE
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

#include "actbridge.h"
#include "dexvm.h"
#include "jni.h"

/* The runner supplies these; nothing here needs them. */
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

extern int androidrt_canvas_resize(int w, int h);
extern void androidrt_activity_drawFrame(void);
extern void androidrt_activity_pumpFrameNow(void);
extern void androidrt_activity_pumpInput(void);
extern int androidrt_activity_hasContentView(void);
extern int androidrt_surface_postCount(void);
extern int androidrt_surface_announced(void);
extern int androidrt_surface_wantsNative(void);
extern int android_windowFromSurfaceUsed(void);
extern ANativeWindow *android_currentWindow(void);
extern ANativeWindow *ANativeWindow_fromSurface(void *env, void *surface);

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " - " : "", detail ? detail : "");
        failures++;
    }
}

static int read_int(const char *cls, const char *name, int32_t *out) {
    ApakJValue v;
    memset(&v, 0, sizeof v);
    if (apak_jniStaticGet(cls, name, &v) != 0) return -1;
    *out = v.i;
    return 0;
}

static void expect_int(const char *cls, const char *name, int32_t want) {
    int32_t got = -99999;
    char buf[160];
    if (read_int(cls, name, &got) != 0) {
        snprintf(buf, sizeof buf, "%s.%s is not readable", cls, name);
        check(0, name, buf);
        return;
    }
    snprintf(buf, sizeof buf, "want %d, got %d", (int)want, (int)got);
    check(got == want, name, got == want ? NULL : buf);
}

int main(int argc, char **argv) {
    ApakJniConfig cfg;

    if (argc < 2) {
        fprintf(stderr, "usage: %s path/to/game.apk\n", argv[0]);
        return 2;
    }

    check(apak_dexvmLoad(argv[1]) == 1, "the game's classes.dex opens", NULL);
    check(apak_dexvmHasMethod("test.GameView", "onDraw", "(Landroid/graphics/Canvas;)V"),
          "GameView.onDraw is in the DEX", NULL);
    check(apak_dexvmHasMethod("test.GameView", "onTouchEvent", "(Landroid/view/MotionEvent;)Z"),
          "GameView.onTouchEvent is in the DEX", NULL);
    check(apak_dexvmHasMethod("test.Worker", "run", "()V"), "Worker.run is in the DEX", NULL);
    check(apak_dexvmHasMethod("test.GameActivity", "doFrame", "(J)V"),
          "the Activity's doFrame is in the DEX", NULL);
    check(apak_dexvmCanRun("test.GameActivity"), "the game activity is runnable", NULL);

    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "test";
    cfg.activityClass = "test.GameActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = argv[1];
    cfg.stagedRoot = ".";
    cfg.libDir = ".";
    cfg.dataRoot = ".";
    cfg.filesDir = ".";
    cfg.externalDir = ".";
    cfg.obbDir = ".";
    cfg.cacheDir = ".";
    cfg.model = "Smoke";
    cfg.board = "smoke";
    cfg.panelW = 640;
    cfg.panelH = 480;
    cfg.dpi = 160.0f;
    cfg.sdkVersion = 28;
    cfg.bindApkClasses = apak_dexvmBind;
    apak_jniInit(&cfg);

    check(apak_jniEnabled(), "the Java environment started", NULL);
    check(apak_dexvmStartActivity() == 0, "the game's onCreate runs", NULL);
    check(androidrt_activity_hasContentView(), "the game set a content view", NULL);

    /* Thread.start(): the worker's run() really ran before join() returned. */
    expect_int("test/GameActivity", "workerRuns", 1);

    /* The first frame draws the custom View and announces the surface. */
    androidrt_canvas_resize(640, 480);
    androidrt_activity_drawFrame();
    expect_int("test/GameView", "draws", 1);
    expect_int("test/GameActivity", "surfaceCreatedCalls", 1);
    expect_int("test/GameActivity", "surfaceChangedCalls", 1);
    check(androidrt_surface_announced() == 1, "surfaceCreated was announced to the game", NULL);

    /* Choreographer: doFrame(nanos) runs and posts a surface frame. */
    androidrt_activity_pumpFrameNow();
    expect_int("test/GameActivity", "frames", 1);
    check(androidrt_surface_postCount() == 1, "doFrame posted a surface frame", NULL);

    /* A posted surface frame is what gets presented: the draw pass must not
     * clear the game's pixels and repaint the (SurfaceView) tree over it. */
    androidrt_activity_drawFrame();
    expect_int("test/GameView", "draws", 1);

    /* Input: the real queue, the real pump, the game's own handlers. */
    android_inputQueueCreate();
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_DOWN, 100.0f, 120.0f, 1);
    android_inputInjectTouch(1, AMOTION_EVENT_ACTION_UP, 100.0f, 120.0f, 1);
    android_inputInjectKey(1, AINPUT_SOURCE_KEYBOARD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BUTTON_A, 0);
    androidrt_activity_pumpInput();
    expect_int("test/GameView", "touches", 2);
    expect_int("test/GameView", "lastAction", AMOTION_EVENT_ACTION_UP);
    expect_int("test/GameActivity", "lastKey", AKEYCODE_BUTTON_A);

    /* doFrame reposts itself, as every Choreographer game does, so the next
     * pump runs exactly one more frame. */
    androidrt_activity_pumpFrameNow();
    expect_int("test/GameActivity", "frames", 2);
    check(androidrt_surface_postCount() == 2, "the second frame posted too", NULL);

    /* A native SurfaceView renderer gets its Surface and then a real
     * ANativeWindow, which is what ANativeWindow_fromSurface answers. */
    {
        ApakJObject *holder = apak_jniNewInstance("android/view/SurfaceHolder");
        ApakJValue surface;
        memset(&surface, 0, sizeof surface);
        check(holder != NULL, "SurfaceHolder can be constructed", NULL);
        check(holder && apak_jniCallMethod(NULL, holder, "getSurface", "()Landroid/view/Surface;", NULL, &surface) == 0 &&
                  surface.l != NULL,
              "getSurface returns a Surface", NULL);
        check(androidrt_surface_wantsNative() == 1, "getSurface switches the activity to the native surface path", NULL);
        check(android_currentWindow() != NULL, "the native ANativeWindow exists for EGL", NULL);
        check(android_windowFromSurfaceUsed() == 0, "fromSurface is not marked before native code asks for it", NULL);
        check(ANativeWindow_fromSurface(NULL, surface.l) != NULL, "ANativeWindow_fromSurface returns the window", NULL);
        check(android_windowFromSurfaceUsed() == 1, "fromSurface marks the native renderer as active", NULL);
    }

    apak_dexvmReport();
    apak_jniReport();
    apak_dexvmFree();
    if (failures) {
        printf("FAILED: %d Java game check(s)\n", failures);
        return 1;
    }
    printf("SUCCESS: the Java game loop, surface and input all ran\n");
    return 0;
}
