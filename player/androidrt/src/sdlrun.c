/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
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

/* SDL 1.2's Java glue asks these of the activity before it starts SDL_main;
 * leaving them to the Context phantom answered null/zero, which sends SDL's
 * file setup down its fallback path. They are the same values Context answers. */
static ApakJObject *sdlNewFile(const char *path) {
    ApakJObject *o = apak_jniNewInstance("java/io/File");
    if (o) apak_jniSetPayload(o, strdup(path ? path : ""), free);
    return o;
}
IMPL(sdl_filesDir) { c->ret.l = sdlNewFile(apak_jniConfig()->filesDir); }
IMPL(sdl_externalFilesDir) { c->ret.l = sdlNewFile(apak_jniConfig()->externalDir); }
IMPL(sdl_locale) {
    char loc[32];
    ApakJObject *o;
    apak_jniLocale(loc, sizeof loc);
    o = apak_jniNewInstance("java/util/Locale");
    if (o) apak_jniSetPayload(o, strdup(loc), free);
    c->ret.l = o;
}

/* The static methods SDL's nativeSetupJNI caches on SDLActivity. A method
 * this table leaves out still resolves (the JNI layer answers a phantom with
 * a zero), but naming them here is the difference between "SDL asked for
 * something this runtime does not do" and a default nobody logged. */
static const ApakJMethodDef kSdlActivity[] = {
    { "getNativeSurface", "()Landroid/view/Surface;", 1, sdl_nativeSurface },
    { "getContext", "()Landroid/content/Context;", 1, sdl_context },
    { "getFilesDir", "()Ljava/io/File;", 1, sdl_filesDir },
    { "getExternalFilesDir", "(Ljava/lang/String;)Ljava/io/File;", 1, sdl_externalFilesDir },
    { "getLocale", "()Ljava/util/Locale;", 1, sdl_locale },
    { "getCurrentOrientation", "()I", 1, sdl_zero },
    { "vibrate", "(I)V", 1, sdl_noop },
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

/* SDLActivity's Java onCreate also hands SDL its HID device manager:
 * HIDDeviceManager.acquire(this) constructs the manager, and that constructor
 * calls the native HIDDeviceRegisterCallback. The native is what remembers the
 * JavaVM (env->GetJavaVM into hidapi's g_JVM) and the callback class, and the
 * bundled hidapi attaches its own thread through that JavaVM in hid_init().
 * Without the call, the first SDL_Init that touches joysticks dereferences a
 * null JavaVM (PLATFORM_hid_init, `AttachCurrentThread` on x0 = 0); this host
 * has no USB or Bluetooth HID manager, so the manager reports no devices. */
#define SDL_HID_MANAGER "org/libsdl/app/HIDDeviceManager"

IMPL(sdl_hid_true) { c->ret.z = 1; }
IMPL(sdl_hid_minus1) { c->ret.i = -1; }

static const ApakJMethodDef kSdlHidManager[] = {
    { "initialize", "(ZZ)Z", 1, sdl_hid_true },
    { "openDevice", "(I)Z", 1, sdl_false_ },
    { "sendOutputReport", "(I[B)I", 1, sdl_hid_minus1 },
    { "sendFeatureReport", "(I[B)I", 1, sdl_hid_minus1 },
    { "getFeatureReport", "(I[B)Z", 1, sdl_false_ },
    { "closeDevice", "(I)V", 1, sdl_noop },
    { NULL, NULL, 0, NULL },
};

static void sdlDefine(void) {
    static const ApakJClassDef defs[] = {
        { SDL_ACTIVITY, "android/app/Activity", kSdlActivity, NULL },
        { SDL_HID_MANAGER, "java/lang/Object", kSdlHidManager, NULL },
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

/* SDLActivity.onCreate also sets up the two Java manager classes SDL talks to
 * (audio devices and controllers). Their natives are registered on those
 * classes by SDL's JNI_OnLoad; Java calls them before starting SDL_main, and
 * SDL_INIT_GAMECONTROLLER expects the controller manager to be set up. */
/* apak_ldCallSymbolEverywhere's shape: (function we called, arg1, arg2). */
static void callHidRegister(void *p, void *env, void *thiz) {
    ((void (*)(void *, void *))p)(env, thiz);
}

static void sdlCallClass(const char *cls, const char *name, const char *sig) {
    ApakJClass *c = apak_jniFindClass(cls);
    if (!c) return;
    apak_jniCallNative(apak_jniMainEnv(), (ApakJObject *)c, cls, name, sig, NULL, NULL);
}

/* bionicld.c: the loaded library's own copy, for SDL_GetError below. Weak so
 * the host SDL driver test (which has no bionic loader) links without it. */
#if defined(__linux__)
void *apak_ldSymBundled(const char *name) __attribute__((weak));
int apak_ldFindExporter(const char *symbol, char *out, size_t cap) __attribute__((weak));
void *apak_ldOpen(const char *nameOrPath) __attribute__((weak));
void *apak_ldSymSelf(void *handle, const char *name) __attribute__((weak));
void apak_ldCallSymbolEverywhere(const char *symbol, void (*fn)(void *, void *, void *), void *a,
                                 void *b) __attribute__((weak));
#endif

struct SdlMain {
    const char *lib;
    const char *func;
    int sdl1;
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
    if (m->sdl1) {
        /* SDL 1.2's Java SDLActivity.nativeInit(String) is the only caller of
         * the game's SDL_main, exactly as SDL2's nativeRunMain is. The
         * library's own libsdl_main.so exports it; the game library stays
         * loaded and its SDL_main is resolved against it. */
        lib = apak_jniRetain(apak_jniNewString(m->lib));
        a[0].l = lib;
        fprintf(stderr, SDL_TAG "running nativeInit(%s)\n", m->lib);
        if (lib)
            status = sdlCallOn(env, "nativeInit", "(Ljava/lang/String;)V", a, &r) == 0 ? 0 : -1;
        else
            fprintf(stderr, SDL_TAG "could not build nativeInit's argument\n");
        apak_jniRelease(lib);
    } else {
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
    }
    m->status = status;
    if (m->sdl1) {
        /* SDL 1.2's nativeInit starts SDL_main with SDL_CreateThread and
         * returns; Android's Java side keeps the activity (and the process)
         * alive while that thread runs. Marking the run done here would exit
         * the process before SDL_main got a frame. Only a failed call ends it. */
        if (status != 0) {
            fprintf(stderr, SDL_TAG "nativeInit returned %d — SDL 1.2 did not start\n", status);
            pthread_mutex_lock(&g_main.lock);
            g_main.done = 1;
            g_main.status = 3;
            pthread_mutex_unlock(&g_main.lock);
        } else {
            fprintf(stderr, SDL_TAG "nativeInit returned; SDL_main runs on SDL's own thread\n");
        }
        return NULL;
    }
    if (status != 0) {
        /* The game's own main usually reports the reason through SDL's log;
         * this is the error string it left behind, so a failed start names a
         * cause instead of only a status. */
        typedef const char *(*GetErrorFn)(void);
        GetErrorFn getError = NULL;
#if defined(__linux__)
        if (apak_ldSymBundled) getError = (GetErrorFn)apak_ldSymBundled("SDL_GetError");
#endif
        fprintf(stderr, SDL_TAG "%s returned %d%s%s\n", m->func, status, getError ? "; SDL error: " : "",
                getError ? getError() : "");
    } else {
        fprintf(stderr, SDL_TAG "%s returned 0\n", m->func);
    }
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

static int runSdlActivity(ActivityRunner *runner, const char *libPath, const char *funcName, int sdl1) {
    ANativeActivity shell;
    struct SdlMain m;
    pthread_t thread;
    int haveThread = 0;
    int w = 1280, h = 720, iteration = 0;
    int smokeLimit = envInt("ANDROIDRT_SMOKE_FRAMES"), smokeInput = envInt("ANDROIDRT_SMOKE_INPUT");
    ApakJValue a[8], r;

    if (!apak_jniEnabled()) {
        fprintf(stderr, SDL_TAG "%s is an SDL game, which needs the Java environment — "
                        "ANDROIDPAK_JNI=off cannot run it\n",
                libPath);
        return 3;
    }
#if defined(__linux__)
    if (sdl1 && apak_ldFindExporter) {
        char other[4096];
        if (!apak_ldFindExporter("Java_org_libsdl_app_SDLActivity_nativeInit", other, sizeof other)) {
            fprintf(stderr, SDL_TAG "%s exports no nativeInit — not an SDL 1.2 library this "
                            "runtime can drive\n", libPath);
            return 3;
        }
    }
#endif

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
    trace(sdl1 ? "SDLActivity.onCreate (nativeInit)" : "SDLActivity.onCreate (nativeSetupJNI)");
    if (!sdl1) {
        memset(&r, 0, sizeof r);
        if (sdlCall("nativeSetupJNI", "()I", NULL, &r) != 0) {
            fprintf(stderr, SDL_TAG "%s does not export nativeSetupJNI — not an SDL2 library this "
                            "runtime can drive\n", libPath);
            return 3;
        }

        /* The surface and its size exist before SDL_main, as they do on a device
         * after onResume: SDL's video init reads Android_SurfaceWidth/Height and
         * asks Java for the Surface. SDL 1.2 does not have these calls; its
         * nativeInit gets the Surface from the same Java class. */
        sdlCallClass("org/libsdl/app/SDLAudioManager", "nativeSetupJNI", "()V");
        sdlCallClass("org/libsdl/app/SDLControllerManager", "nativeSetupJNI", "()V");
        /* HIDDeviceManager.acquire(activity) — see kSdlHidManager above. SDL calls
         * this from Java before SDL_main, and its native half is what gives SDL's
         * bundled hidapi a JavaVM to attach with. */
        {
            ApakJObject *mgr = apak_jniNewInstance(SDL_HID_MANAGER);
            int ok = 0;
            if (mgr) {
                /* The native that fills hidapi's JavaVM lives in whichever library
                 * carries SDL's Java glue. An APK that ships libSDL2.so (Cataclysm,
                 * SRB2) can carry it twice — libSDL2.so and a copy linked into the
                 * app — and each copy has its own hidapi statics, so every exporter
                 * is called, not just the first one found. */
#if defined(__linux__)
                if (apak_ldCallSymbolEverywhere) {
                    apak_ldCallSymbolEverywhere(
                        "Java_org_libsdl_app_HIDDeviceManager_HIDDeviceRegisterCallback", callHidRegister,
                        apak_jniMainEnv(), mgr);
                    ok = 1;
                }
#endif
                if (!ok && apak_jniCallNative(apak_jniMainEnv(), mgr, SDL_HID_MANAGER, "HIDDeviceRegisterCallback",
                                              "()V", NULL, NULL) == 0) {
                    ok = 1;
                }
            }
            if (ok)
                fprintf(stderr, SDL_TAG "HIDDeviceManager registered (no USB/Bluetooth HID devices on this host)\n");
            else
                fprintf(stderr, SDL_TAG "no HIDDeviceRegisterCallback in this SDL build — hidapi would start without a JavaVM\n");
            apak_jniRelease(mgr);
        }

        memset(a, 0, sizeof a);
        a[0].i = w;
        a[1].i = h;
        a[2].i = w;
        a[3].i = h;
        a[4].f = 60.0f;
        sdlCall("nativeSetScreenResolution", "(IIIIF)V", a, &r);
        sdlCall("onNativeSurfaceCreated", "()V", NULL, &r);
        sdlCall("onNativeSurfaceChanged", "()V", NULL, &r);
    }
    apak_jniEvent(APAK_JNI_EV_AFTER_ONCREATE);

    memset(&m, 0, sizeof m);
    m.lib = libPath;
    m.func = funcName ? funcName : "SDL_main";
    m.sdl1 = sdl1;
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
    if (!sdl1) sdlCall("onNativeSurfaceDestroyed", "()V", NULL, &r);
    android_inputQueueDestroy(android_inputQueueCurrent());
    trace("onDestroy");
    apak_jniEvent(APAK_JNI_EV_DESTROY);
    apak_jniRelease(g_surface);
    g_surface = NULL;
    return runner->exitCode;
}

int runSdl2Activity(ActivityRunner *runner, const char *libPath, const char *funcName) {
    return runSdlActivity(runner, libPath, funcName, 0);
}

int runSdl1Activity(ActivityRunner *runner, const char *libPath) {
    return runSdlActivity(runner, libPath, NULL, 1);
}
