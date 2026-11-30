/* sdlrun.c — SDL2 games without SDL's Java activity.
 *
 * SDL2 on Android is split in two: the native library (libSDL2.so plus the
 * game's own libmain.so/lib<game>.so) and a Java class,
 * org.libsdl.app.SDLActivity, whose onCreate calls nativeSetupJNI(), starts
 * a thread that calls nativeRunMain(library, function, arguments), and whose
 * surface callbacks call nativeSetScreenResolution / onNativeSurfaceCreated /
 * onNativeSurfaceChanged. The game's `main` (SDL_main) is only ever reached
 * through that Java thread, so a runtime that executes no bytecode used to
 * refuse these APKs as "Java bytecode, nothing to start".
 *
 * This file plays SDLActivity's side in C, with the runtime's JNI layer as
 * the Java environment:
 *
 *   1. define org.libsdl.app.SDLActivity with the methods SDL calls back
 *      into (getNativeSurface, getContext, getDisplayDPI, initTouch and the
 *      no-op window/clipboard/cursor calls);
 *   2. nativeSetupJNI — SDL caches those method IDs and the activity class;
 *   3. nativeSetScreenResolution, onNativeSurfaceCreated/Changed — the
 *      surface exists before SDL_main runs, as it does after a device's
 *      onResume;
 *   4. nativeRunMain(lib, "SDL_main", no args) on a thread of its own. SDL's
 *      dlopen goes through the runtime's bionic loader, so the library it
 *      dlopens is the same object the runner already loaded;
 *   5. the main thread keeps the queue and the loop alive, delivering keys
 *      as onNativeKeyDown/onNativeKeyUp, until SDL_main returns.
 *
 * The Java work SDLActivity does that is not needed to run a game — the
 * audio/controller Java managers, text input, the touch overlay — is not
 * executed here; SDL answers those calls itself when its own code asks.
 */
#define _GNU_SOURCE
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include "actbridge.h"
#include "device.h"
#include "jni.h"

#define SDL_ACTIVITY "org/libsdl/app/SDLActivity"
#define SDL_TAG "[androidrt][sdl] "

static int envInt(const char *name) {
    const char *v = getenv(name);
    return v && *v ? atoi(v) : 0;
}

static void trace(const char *what) { fprintf(stderr, "[androidrt] lifecycle: %s\n", what); }

/* ── the Java side: org.libsdl.app.SDLActivity ───────────────────────── */

#define IMPL(name) static void name(ApakJCall *c)

static ApakJObject *g_surface;

IMPL(sdl_zero) { c->ret.i = 0; }
IMPL(sdl_false_) { c->ret.z = 0; }
IMPL(sdl_true_) { c->ret.z = 1; }
IMPL(sdl_noop) { (void)c; }
IMPL(sdl_null) { c->ret.l = NULL; }
/* Android_JNI_GetNativeWindow: the Surface SDL asks for is the one the
 * runtime's window backend issued; ANativeWindow_fromSurface answers its
 * ANativeWindow. Returning NULL here is how a title ends up creating an EGL
 * surface for EGL_NO_NATIVE_WINDOW. */
IMPL(sdl_nativeSurface) {
    /* SDL's own next step (Android_JNI_GetNativeWindow) is
     * ANativeWindow_fromSurface on this object; do it once here so the log
     * says which window the game's EGL surface will be created against. */
    ANativeWindow *window = ANativeWindow_fromSurface(c->env, g_surface);
    fprintf(stderr, SDL_TAG "getNativeSurface answered a Surface with window %dx%d\n",
            window ? ANativeWindow_getWidth(window) : 0, window ? ANativeWindow_getHeight(window) : 0);
    c->ret.l = g_surface;
}
IMPL(sdl_context) { c->ret.l = apak_jniActivity(); }
IMPL(sdl_displayDPI) {
    const ApakJniConfig *cfg = apak_jniConfig();
    ApakJObject *o = apak_jniNewInstance("android/util/DisplayMetrics");
    ApakJValue v;
    float density;
    if (!o) return;
    density = cfg->dpi > 0 ? cfg->dpi / 160.0f : 1.0f;
    memset(&v, 0, sizeof v);
    v.i = cfg->panelW;
    apak_jniFieldSet(o, "widthPixels", v);
    v.i = cfg->panelH;
    apak_jniFieldSet(o, "heightPixels", v);
    v.i = (int32_t)(cfg->dpi > 0 ? cfg->dpi : 160.0f);
    apak_jniFieldSet(o, "densityDpi", v);
    v.f = density;
    apak_jniFieldSet(o, "density", v);
    apak_jniFieldSet(o, "scaledDensity", v);
    v.f = cfg->dpi > 0 ? cfg->dpi : 160.0f;
    apak_jniFieldSet(o, "xdpi", v);
    apak_jniFieldSet(o, "ydpi", v);
    c->ret.l = o;
}

/* The static methods SDL's nativeSetupJNI caches on SDLActivity. A method
 * this table leaves out still resolves (the JNI layer answers a phantom with
 * a zero), but naming them here is the difference between "SDL asked for
 * something this runtime does not do" and a default nobody logged. */
static const ApakJMethodDef kSdlActivity[] = {
    { "getNativeSurface", "()Landroid/view/Surface;", 1, sdl_nativeSurface },
    { "getContext", "()Landroid/content/Context;", 1, sdl_context },
    { "getDisplayDPI", "()Landroid/util/DisplayMetrics;", 1, sdl_displayDPI },
    { "getManifestEnvironmentVariables", "()Z", 1, sdl_false_ },
    { "initTouch", "()V", 1, sdl_noop },
    { "isAndroidTV", "()Z", 1, sdl_false_ },
    { "isChromebook", "()Z", 1, sdl_false_ },
    { "isDeXMode", "()Z", 1, sdl_false_ },
    { "isScreenKeyboardShown", "()Z", 1, sdl_false_ },
    { "isTablet", "()Z", 1, sdl_false_ },
    { "manualBackButton", "()V", 1, sdl_noop },
    { "minimizeWindow", "()V", 1, sdl_noop },
    { "openURL", "(Ljava/lang/String;)I", 1, sdl_zero },
    { "requestPermission", "(Ljava/lang/String;I)V", 1, sdl_noop },
    { "sendMessage", "(II)Z", 1, sdl_false_ },
    { "setActivityTitle", "(Ljava/lang/String;)Z", 1, sdl_true_ },
    { "setCustomCursor", "(I)Z", 1, sdl_false_ },
    { "createCustomCursor", "([IIIII)I", 1, sdl_zero },
    { "destroyCustomCursor", "(I)V", 1, sdl_noop },
    { "setOrientation", "(IIZLjava/lang/String;)V", 1, sdl_noop },
    { "setRelativeMouseEnabled", "(Z)Z", 1, sdl_false_ },
    { "setSystemCursor", "(I)Z", 1, sdl_true_ },
    { "setWindowStyle", "(Z)V", 1, sdl_noop },
    { "shouldMinimizeOnFocusLoss", "()Z", 1, sdl_false_ },
    { "showTextInput", "(IIII)Z", 1, sdl_false_ },
    { "supportsRelativeMouse", "()Z", 1, sdl_false_ },
    { "clipboardHasText", "()Z", 1, sdl_false_ },
    { "clipboardGetText", "()Ljava/lang/String;", 1, sdl_null },
    { "clipboardSetText", "(Ljava/lang/String;)V", 1, sdl_noop },
    { NULL, NULL, 0, NULL },
};

static void sdlDefine(void) {
    static const ApakJClassDef defs[] = {
        { SDL_ACTIVITY, "android/app/Activity", kSdlActivity, NULL },
        { NULL, NULL, NULL, NULL },
    };
    apak_jniDefineAll(defs);
}

/* ── calling the game's SDL glue ─────────────────────────────────────── */

/* SDLActivity's own class object is what SDL's natives receive as jclass
 * (Java passes SDLActivity.class, not the instance), and that class is where
 * the Java methods above live. */
static void *g_sdlClass;

static int sdlCallOn(void *env, const char *name, const char *sig, const ApakJValue *args, ApakJValue *ret) {
    return apak_jniCallNative(env ? env : apak_jniMainEnv(), (ApakJObject *)g_sdlClass, SDL_ACTIVITY, name, sig,
                              args, ret);
}

static int sdlCall(const char *name, const char *sig, const ApakJValue *args, ApakJValue *ret) {
    return sdlCallOn(apak_jniMainEnv(), name, sig, args, ret);
}

struct SdlMain {
    const char *lib;
    const char *func;
    int status;
};

static struct {
    pthread_mutex_t lock;
    int done;
    int status;
} g_main = { PTHREAD_MUTEX_INITIALIZER, 0, -1 };

static void *sdlMainThread(void *arg) {
    struct SdlMain *m = (struct SdlMain *)arg;
    void *env = apak_jniThreadEnv();
    ApakJObject *lib = NULL, *func = NULL, *args = NULL;
    ApakJValue a[3], r;
    int status = -1;

    memset(a, 0, sizeof a);
    memset(&r, 0, sizeof r);
    lib = apak_jniRetain(apak_jniNewString(m->lib));
    func = apak_jniRetain(apak_jniNewString(m->func));
    args = apak_jniRetain(apak_jniNewStringArray(NULL, 0));
    a[0].l = lib;
    a[1].l = func;
    a[2].l = args;
    fprintf(stderr, SDL_TAG "running %s from %s\n", m->func, m->lib);
    if (lib && func && args)
        status = sdlCallOn(env, "nativeRunMain", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/Object;)I", a, &r) == 0
                     ? r.i
                     : -1;
    else
        fprintf(stderr, SDL_TAG "could not build nativeRunMain's arguments\n");
    apak_jniRelease(lib);
    apak_jniRelease(func);
    apak_jniRelease(args);
    m->status = status;
    fprintf(stderr, SDL_TAG "%s returned %d\n", m->func, status);
    pthread_mutex_lock(&g_main.lock);
    g_main.done = 1;
    g_main.status = status;
    pthread_mutex_unlock(&g_main.lock);
    return NULL;
}

static int mainDone(int *status) {
    int done;
    pthread_mutex_lock(&g_main.lock);
    done = g_main.done;
    if (done) *status = g_main.status;
    pthread_mutex_unlock(&g_main.lock);
    return done;
}

/* ── input: the queue's events as SDLActivity's Java callbacks ───────── */

static void deliverInput(void) {
    AInputQueue *queue = android_inputQueueCurrent();
    AInputEvent *event = NULL;
    ApakJValue a[1], r;
    if (!queue) return;
    while (AInputQueue_getEvent(queue, &event) >= 0 && event) {
        if (AInputEvent_getType(event) == AINPUT_EVENT_TYPE_KEY) {
            int action = AKeyEvent_getAction(event);
            a[0].i = AKeyEvent_getKeyCode(event);
            memset(&r, 0, sizeof r);
            sdlCall(action == AKEY_EVENT_ACTION_DOWN ? "onNativeKeyDown" : "onNativeKeyUp", "(I)V", a, &r);
        }
        AInputQueue_finishEvent(queue, event, 1);
        event = NULL;
    }
}

/* ── the driver ──────────────────────────────────────────────────────── */

int runSdl2Activity(ActivityRunner *runner, const char *libPath, const char *funcName) {
    ANativeActivity shell;
    struct SdlMain m;
    pthread_t thread;
    int haveThread = 0;
    int w = 1280, h = 720, iteration = 0;
    int smokeLimit = envInt("ANDROIDRT_SMOKE_FRAMES"), smokeInput = envInt("ANDROIDRT_SMOKE_INPUT");
    ApakJValue a[8], r;

    if (!apak_jniEnabled()) {
        fprintf(stderr, SDL_TAG "%s is an SDL2 game, which needs the Java environment — "
                        "ANDROIDPAK_JNI=off cannot run it\n",
                libPath);
        return 3;
    }

    sdlDefine();
    g_sdlClass = (void *)apak_jniFindClass(SDL_ACTIVITY);
    if (!g_sdlClass) {
        fprintf(stderr, SDL_TAG "could not define %s\n", SDL_ACTIVITY);
        return 3;
    }
    memset(&shell, 0, sizeof shell);
    shell.vm = apak_jniVM();
    shell.env = apak_jniEnv();
    shell.clazz = apak_jniActivityObject();
    shell.internalDataPath = runner->internalDataPath ? runner->internalDataPath : runner->stagedRoot;
    shell.externalDataPath = runner->externalDataPath ? runner->externalDataPath : runner->stagedRoot;
    shell.sdkVersion = ANDROIDRT_SDK_VERSION;
    shell.assetManager = android_openAssetManager(runner->stagedRoot);
    android_activityInit(&shell, runner);

    apak_devicePanel(&w, &h);
    android_windowBackend(w, h);
    if (!android_inputQueueCreate()) fprintf(stderr, SDL_TAG "no input queue — keys would not reach the game\n");
    g_surface = apak_jniRetain(apak_jniNewInstance("android/view/Surface"));

    apak_jniEvent(APAK_JNI_EV_BEFORE_ONCREATE);
    trace("SDLActivity.onCreate (nativeSetupJNI)");
    memset(&r, 0, sizeof r);
    if (sdlCall("nativeSetupJNI", "()I", NULL, &r) != 0) {
        fprintf(stderr, SDL_TAG "%s does not export nativeSetupJNI — not an SDL2 library this "
                        "runtime can drive\n", libPath);
        return 3;
    }

    /* The surface and its size exist before SDL_main, as they do on a device
     * after onResume: SDL's video init reads Android_SurfaceWidth/Height and
     * asks Java for the Surface. */
    memset(a, 0, sizeof a);
    a[0].i = w;
    a[1].i = h;
    a[2].i = w;
    a[3].i = h;
    a[4].f = 60.0f;
    sdlCall("nativeSetScreenResolution", "(IIIIF)V", a, &r);
    sdlCall("onNativeSurfaceCreated", "()V", NULL, &r);
    sdlCall("onNativeSurfaceChanged", "()V", NULL, &r);
    apak_jniEvent(APAK_JNI_EV_AFTER_ONCREATE);

    memset(&m, 0, sizeof m);
    m.lib = libPath;
    m.func = funcName;
    if (pthread_create(&thread, NULL, sdlMainThread, &m) == 0) haveThread = 1;
    else {
        fprintf(stderr, SDL_TAG "could not start the SDL main thread\n");
        return 3;
    }

    runner->running = 1;
    trace("onResume");
    while (runner->running) {
        int status;
        if (mainDone(&status)) {
            runner->exitCode = status;
            break;
        }
        if (smokeLimit > 0 && ++iteration > smokeLimit) {
            fprintf(stderr, "[androidrt] smoke: %d frames driven, ending run\n", smokeLimit);
            runner->exitCode = 0;
            break;
        }
        if (smokeInput && iteration == 4) {
            fprintf(stderr, "[androidrt] smoke: injecting BUTTON_A down/up\n");
            android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BUTTON_A, 0);
            android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_UP, AKEYCODE_BUTTON_A, 0);
            smokeInput = 0;
        }
        deliverInput();
        apak_jniPump();
        android_pollOnce(16);
    }

    if (haveThread) {
        if (iteration > smokeLimit && smokeLimit > 0) {
            /* The app is still inside SDL_main; the process exits below and
             * the OS reclaims its thread, exactly as Android does. */
            fprintf(stderr, SDL_TAG "the smoke limit ended the run while SDL_main was still going\n");
        } else {
            pthread_join(thread, NULL);
        }
    }
    trace("onPause");
    sdlCall("onNativeSurfaceDestroyed", "()V", NULL, &r);
    android_inputQueueDestroy(android_inputQueueCurrent());
    trace("onDestroy");
    apak_jniEvent(APAK_JNI_EV_DESTROY);
    apak_jniRelease(g_surface);
    g_surface = NULL;
    return runner->exitCode;
}
