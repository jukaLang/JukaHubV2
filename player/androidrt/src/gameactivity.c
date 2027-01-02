/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* gameactivity.c — androidx GameActivity games without Java.
 *
 * A GameActivity game (Minecraft since 1.21.80, most AGDK titles) has no
 * ANativeActivity_onCreate. Its native library embeds GameActivity's C++
 * glue, which is driven by the Java class com.google.androidgamesdk.
 * GameActivity through natives: initializeNativeCode (which runs the game's
 * GameActivity_onCreate and starts android_main), onStartNative,
 * onSurfaceCreatedNative, onKeyDownNative ... The glue then builds its own
 * GameActivity / GameActivityKeyEvent structs from the Java objects it is
 * handed, by calling KeyEvent.getKeyCode() & co. through JNI.
 *
 * So this file plays the Java side, exactly the "official entry point"
 * approach: it never allocates GameActivity structs itself (their layout
 * changes between GameActivity releases). Natives are found in the game's
 * RegisterNatives tables or as exported Java_com_google_androidgamesdk_
 * GameActivity_* symbols; a native whose descriptor this runtime does not
 * know is not called (logged), and passing extra trailing arguments to an
 * older, shorter native is harmless in both supported ABIs.
 *
 * UNVERIFIED with a real GameActivity game: host-tested against a fake glue
 * (tests/smoke/fake_gameact.c) that registers the natives in JNI_OnLoad and
 * reads KeyEvents back through JNI, the way the real glue does.
 */
#define _GNU_SOURCE
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "actbridge.h"
#include "device.h"
#include "jni.h"

#define GA "com/google/androidgamesdk/GameActivity"
#define GA_TAG "[androidrt][gameactivity] "

/* activity.c */
int runner_nextEvent(void);

/* ── the Java classes the glue calls back into ─────────────────────── */

#define IMPL(name) static void name(ApakJCall *c)

static ApakJObject *insets(void) {
    ApakJObject *o = apak_jniNewInstance("androidx/core/graphics/Insets");
    return o; /* all four edges 0: a full-screen panel without cutouts */
}
static ApakJObject *windowInsets(void) {
    return apak_jniNewInstance("android/view/WindowInsets");
}
IMPL(ga_insets) { c->ret.l = insets(); }
IMPL(ga_window_insets) { c->ret.l = windowInsets(); }
IMPL(ga_noop) { (void)c; }
static int64_t g_handle;
IMPL(ga_finish) {
    (void)c;
    apak_jniFinish();
}
IMPL(ga_native_handle) { c->ret.j = g_handle; }
IMPL(ga_config_init) {
    const ApakJniConfig *cfg = apak_jniConfig();
    ApakJValue v;
    int w = cfg->panelW > 0 ? cfg->panelW : 1280;
    int h = cfg->panelH > 0 ? cfg->panelH : 720;
    float dpi = cfg->dpi > 0 ? cfg->dpi : 160.0f;
    int wdp = (int)((float)w * 160.0f / dpi + 0.5f);
    int hdp = (int)((float)h * 160.0f / dpi + 0.5f);
    memset(&v, 0, sizeof v);
    v.i = w > h ? 2 : 1; /* Configuration.ORIENTATION_LANDSCAPE / PORTRAIT */
    apak_jniFieldSet(c->self, "orientation", v);
    v.i = 1; /* TOUCHSCREEN_FINGER */
    apak_jniFieldSet(c->self, "touchscreen", v);
    v.i = 1; /* KEYBOARD_NOKEYS */
    apak_jniFieldSet(c->self, "keyboard", v);
    v.i = 2; /* KEYBOARDHIDDEN_YES */
    apak_jniFieldSet(c->self, "keyboardHidden", v);
    v.i = 2;
    apak_jniFieldSet(c->self, "hardKeyboardHidden", v);
    v.i = 1; /* NAVIGATION_NONAV */
    apak_jniFieldSet(c->self, "navigation", v);
    v.i = 2;
    apak_jniFieldSet(c->self, "navigationHidden", v);
    v.i = 0x20; /* SCREENLAYOUT_SIZE_NORMAL */
    apak_jniFieldSet(c->self, "screenLayout", v);
    v.i = 0x11; /* UI_MODE_TYPE_NORMAL | UI_MODE_NIGHT_NO */
    apak_jniFieldSet(c->self, "uiMode", v);
    v.i = (int)(dpi + 0.5f);
    apak_jniFieldSet(c->self, "densityDpi", v);
    v.i = wdp;
    apak_jniFieldSet(c->self, "screenWidthDp", v);
    v.i = hdp;
    apak_jniFieldSet(c->self, "screenHeightDp", v);
    v.i = wdp < hdp ? wdp : hdp;
    apak_jniFieldSet(c->self, "smallestScreenWidthDp", v);
    v.f = 1.0f;
    apak_jniFieldSet(c->self, "fontScale", v);
    v.i = 0;
    apak_jniFieldSet(c->self, "mcc", v);
    apak_jniFieldSet(c->self, "mnc", v);
    apak_jniFieldSet(c->self, "colorMode", v);
    apak_jniFieldSet(c->self, "fontWeightAdjustment", v);
}
IMPL(ins_of) {
    ApakJObject *o = apak_jniNewInstance("androidx/core/graphics/Insets");
    const char *names[4] = { "left", "top", "right", "bottom" };
    int i;
    for (i = 0; o && i < 4; i++) {
        ApakJValue v;
        v.j = 0;
        v.i = c->args[i].i;
        apak_jniFieldSet(o, names[i], v);
    }
    c->ret.l = o;
}

static const ApakJMethodDef kGameActivity[] = {
    /* Different androidx GameActivity releases declare getWindowInsets with
     * different return types; match each so the glue never gets a null. */
    { "getWindowInsets", "()Landroidx/core/graphics/Insets;", 0, ga_insets },
    { "getWindowInsets", "(I)Landroidx/core/graphics/Insets;", 0, ga_insets },
    { "getWindowInsets", "()Landroid/view/WindowInsets;", 0, ga_window_insets },
    { "getWindowInsets", "(I)Landroid/view/WindowInsets;", 0, ga_window_insets },
    { "getWaterfallInsets", "()Landroidx/core/graphics/Insets;", 0, ga_insets },
    { "setWindowFlags", "(II)V", 0, ga_noop },
    { "setImeEditorInfoFields", "(III)V", 0, ga_noop },
    { "finish", "()V", 0, ga_finish },
    { "getGameActivityNativeHandle", "()J", 0, ga_native_handle },
    { NULL, NULL, 0, NULL },
};
static const ApakJFieldDef kInsetsFields[] = {
    { "left", "I", 0 }, { "top", "I", 0 }, { "right", "I", 0 }, { "bottom", "I", 0 }, { NULL, NULL, 0 },
};
static const ApakJMethodDef kInsets[] = {
    { "of", "(IIII)Landroidx/core/graphics/Insets;", 1, ins_of },
    { NULL, NULL, 0, NULL },
};
static const ApakJMethodDef kGaConfig[] = {
    { "<init>", "()V", 0, ga_config_init },
    { NULL, NULL, 0, NULL },
};

void apak_gameActivityDefine(void);
void apak_gameActivityDefine(void) {
    static const ApakJClassDef defs[] = {
        { GA, "android/app/Activity", kGameActivity, NULL },
        { "androidx/core/graphics/Insets", "java/lang/Object", kInsets, kInsetsFields },
        { "com/google/androidgamesdk/Config", "android/content/res/Configuration", kGaConfig, NULL },
        { NULL, NULL, NULL, NULL },
    };
    apak_jniDefineAll(defs);
}

/* ── calling the glue ──────────────────────────────────────────────── */

/* Call GameActivity.<name> on the activity with the descriptor the game
 * registered when it matches one of `known`, else the first known form. */
static int callNative(const char *name, const char *const *known, const ApakJValue *args, ApakJValue *ret) {
    const char *reg = apak_jniNativeSig(GA, name);
    const char *sig = known[0];
    int i;
    if (reg[0]) {
        for (i = 0; known[i]; i++)
            if (strcmp(reg, known[i]) == 0) sig = known[i];
        if (strcmp(reg, sig) != 0) {
            char key[96];
            snprintf(key, sizeof key, "ga-sig %s", name);
            apak_jniLogOnce(key, "GameActivity.%s is registered as %s — a form this runtime does not drive; skipped",
                            name, reg);
            return -1;
        }
    }
    return apak_jniCallNative(apak_jniMainEnv(), apak_jniActivity(), GA, name, sig, args, ret);
}

static void callHandle(const char *name) {
    static const char *const sig[] = { "(J)V", NULL };
    ApakJValue a[1];
    a[0].j = g_handle;
    callNative(name, sig, a, NULL);
}

static int hasNative(const char *name, const char *sig) {
    return apak_jniHasNative(GA, name, sig);
}

/* Some GameActivity versions register onDestroyNative, older ones
 * terminateNativeCode; call whichever the game actually provides. */
static void callDestroy(void) {
    if (hasNative("onDestroyNative", "(J)V")) callHandle("onDestroyNative");
    else if (hasNative("terminateNativeCode", "(J)V")) callHandle("terminateNativeCode");
    else fprintf(stderr, GA_TAG "the game has no GameActivity destroy native — teardown is Java-only\n");
}

static void callHandleBool(const char *name, int value) {
    static const char *const sig[] = { "(JZ)V", NULL };
    ApakJValue a[2];
    memset(a, 0, sizeof a);
    a[0].j = g_handle;
    a[1].z = (uint8_t)(value ? 1 : 0);
    callNative(name, sig, a, NULL);
}

static int64_t nowNs(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000LL + ts.tv_nsec;
}

/* One queued input event → onKeyDownNative/onKeyUpNative/onTouchEventNative. */
static void deliverInput(AInputQueue *queue) {
    static const char *const keySig[] = { "(JLandroid/view/KeyEvent;)Z", NULL };
    static const char *const touchSig[] = { "(JLandroid/view/MotionEvent;)Z", NULL };
    static const char *const touchLongSig[] = {
        "(JLandroid/view/MotionEvent;IIIIIJJIIIIIIFF)Z", NULL
    };
    AInputEvent *ev = NULL;
    while (AInputQueue_getEvent(queue, &ev) >= 0 && ev) {
        ApakJValue a[17], r;
        ApakJObject *obj = NULL;
        memset(a, 0, sizeof a);
        a[0].j = g_handle;
        if (AInputEvent_getType(ev) == AINPUT_EVENT_TYPE_KEY) {
            ApakKeyEventData k;
            memset(&k, 0, sizeof k);
            k.deviceId = AInputEvent_getDeviceId(ev);
            k.source = AInputEvent_getSource(ev);
            k.action = AKeyEvent_getAction(ev);
            k.keyCode = AKeyEvent_getKeyCode(ev);
            k.repeatCount = AKeyEvent_getRepeatCount(ev);
            k.metaState = AKeyEvent_getMetaState(ev);
            k.eventTimeNs = k.downTimeNs = nowNs();
            obj = apak_jniRetain(apak_jniNewKeyEvent(&k));
            a[1].l = obj;
            callNative(k.action == AKEY_EVENT_ACTION_DOWN ? "onKeyDownNative" : "onKeyUpNative", keySig, a, &r);
        } else {
            ApakMotionEventData m;
            int axis;
            int64_t eventTime = AMotionEvent_getEventTime(ev);
            int64_t downTime = AMotionEvent_getDownTime(ev);
            const char *reg = apak_jniNativeSig(GA, "onTouchEventNative");
            int longForm = reg[0] ? strcmp(reg, touchLongSig[0]) == 0
                                  : hasNative("onTouchEventNative", touchLongSig[0]);
            memset(&m, 0, sizeof m);
            m.deviceId = AInputEvent_getDeviceId(ev);
            m.source = AInputEvent_getSource(ev);
            m.action = AMotionEvent_getAction(ev);
            m.toolType = AMotionEvent_getToolType(ev, 0);
            m.metaState = AMotionEvent_getMetaState(ev);
            m.flags = AMotionEvent_getFlags(ev);
            m.buttonState = AMotionEvent_getButtonState(ev);
            m.eventTimeNs = eventTime ? eventTime : nowNs();
            m.downTimeNs = downTime ? downTime : m.eventTimeNs;
            for (axis = 0; axis < 19 && axis < APAK_MOTION_AXES; axis++) m.axes[axis] = AMotionEvent_getAxisValue(ev, axis, 0);
            obj = apak_jniRetain(apak_jniNewMotionEvent(&m));
            a[1].l = obj;
            if (longForm) {
                a[2].i = (int32_t)AMotionEvent_getPointerCount(ev);
                a[3].i = (int32_t)AMotionEvent_getHistorySize(ev);
                a[4].i = m.deviceId;
                a[5].i = m.source;
                a[6].i = m.action;
                a[7].j = m.eventTimeNs;
                a[8].j = m.downTimeNs;
                a[9].i = m.flags;
                a[10].i = m.metaState;
                a[11].i = AMotionEvent_getActionButton(ev);
                a[12].i = m.buttonState;
                a[13].i = AMotionEvent_getClassification(ev);
                a[14].i = AMotionEvent_getEdgeFlags(ev);
                a[15].f = AMotionEvent_getXPrecision(ev);
                a[16].f = AMotionEvent_getYPrecision(ev);
            }
            /* Joystick sticks/triggers are generic motion on Android; a
             * game that handles them (Bedrock) listens there, not on touch.
             * AGDK's Java routes both through onTouchEventNative; an older
             * custom glue can register onGenericMotionEventNative. */
            if ((m.source & 0x10) || (m.source & 0x01000000) || m.source == AINPUT_SOURCE_JOYSTICK) {
                if (hasNative("onGenericMotionEventNative", touchSig[0]))
                    callNative("onGenericMotionEventNative", touchSig, a, &r);
                else
                    callNative("onTouchEventNative", longForm ? touchLongSig : touchSig, a, &r);
            } else {
                callNative("onTouchEventNative", longForm ? touchLongSig : touchSig, a, &r);
            }
        }
        if (obj) apak_jniRelease(obj);
        AInputQueue_finishEvent(queue, ev, 1);
        ev = NULL;
    }
}

static int envInt(const char *name) {
    const char *v = getenv(name);
    return v && *v ? atoi(v) : 0;
}

int runGameActivity(ActivityRunner *runner) {
    static const char *const initSig[] = {
        /* 2.x+: with the Configuration; older AGDK builds take
         * com.google.androidgamesdk.Config (a Configuration subclass); 1.x
         * without it (an extra trailing argument to the older form is
         * ignored by its callee). Config first so an exported (unregistered)
         * modern glue receives the class it expects. */
        "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Landroid/content/res/AssetManager;[B"
        "Lcom/google/androidgamesdk/Config;)J",
        "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Landroid/content/res/AssetManager;[B"
        "Landroid/content/res/Configuration;)J",
        "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;Landroid/content/res/AssetManager;[B)J",
        NULL,
    };
    static const char *const surfaceSig[] = { "(JLandroid/view/Surface;)V", NULL };
    static const char *const changedSig[] = { "(JLandroid/view/Surface;III)V", NULL };
    static const char *const redrawSig[] = { "(JLandroid/view/Surface;)V", NULL };
    static const char *const rectSig[] = { "(JIIII)V", NULL };
    static const char *const insetsSig[] = { "(J)V", NULL };
    static const char *const dlErrSig[] = { "()Ljava/lang/String;", NULL };
    ANativeActivity shell; /* plumbing only: the shim's window and finish() */
    ApakJValue a[8], r;
    ApakJObject *files, *obb, *ext, *assets, *config, *surface;
    AInputQueue *queue;
    int w = 1280, h = 720, iteration = 0;
    int smokeLimit = envInt("ANDROIDRT_SMOKE_FRAMES"), smokeInput = envInt("ANDROIDRT_SMOKE_INPUT");
    int smokeTouch = envInt("ANDROIDRT_SMOKE_TOUCH");
    const ApakJniConfig *cfg = apak_jniConfig();
    const char *initReg = apak_jniNativeSig(GA, "initializeNativeCode");
    const char *configClass = strstr(initReg, "com/google/androidgamesdk/Config") || !initReg[0]
                                  ? "com/google/androidgamesdk/Config"
                                  : "android/content/res/Configuration";

    memset(&shell, 0, sizeof shell);
    shell.vm = apak_jniVM();
    shell.env = apak_jniEnv();
    shell.clazz = apak_jniActivityObject();
    android_activityInit(&shell, runner);

    apak_jniEvent(APAK_JNI_EV_BEFORE_ONCREATE);
    fprintf(stderr, "[androidrt] lifecycle: GameActivity.onCreate (initializeNativeCode, config %s)\n", configClass);
    files = apak_jniRetain(apak_jniNewString(cfg->filesDir));
    obb = apak_jniRetain(apak_jniNewString(cfg->obbDir));
    ext = apak_jniRetain(apak_jniNewString(cfg->externalDir));
    apak_jniCallMethod(apak_jniMainEnv(), apak_jniActivity(), "getAssets", "()Landroid/content/res/AssetManager;", NULL,
                       &r);
    assets = apak_jniRetain((ApakJObject *)r.l);
    config = apak_jniRetain(apak_jniNewInstance(configClass));
    apak_jniCallMethod(apak_jniMainEnv(), config, "<init>", "()V", NULL, NULL);
    memset(a, 0, sizeof a);
    a[0].l = files;
    a[1].l = obb;
    a[2].l = ext;
    a[3].l = assets;
    a[4].l = NULL; /* no saved state: every launch is a fresh process */
    a[5].l = config;
    if (callNative("initializeNativeCode", initSig, a, &r) != 0) {
        fprintf(stderr, GA_TAG "the game has no GameActivity.initializeNativeCode (not registered, not exported) — "
                        "cannot start it\n");
        return 4;
    }
    g_handle = r.j;
    apak_jniRelease(files);
    apak_jniRelease(obb);
    apak_jniRelease(ext);
    apak_jniRelease(config);
    apak_jniExceptionReport(apak_jniMainEnv(), "initializeNativeCode");
    if (!g_handle) {
        if (hasNative("getDlError", dlErrSig[0])) {
            memset(&r, 0, sizeof r);
            if (callNative("getDlError", dlErrSig, NULL, &r) == 0 && r.l) {
                const char *msg = apak_jniStringUtf((ApakJObject *)r.l);
                fprintf(stderr, GA_TAG "initializeNativeCode returned no handle — getDlError: %s\n", msg ? msg : "");
            } else {
                fprintf(stderr, GA_TAG "initializeNativeCode returned no handle — the game refused to start\n");
            }
        } else {
            fprintf(stderr, GA_TAG "initializeNativeCode returned no handle — the game refused to start\n");
        }
        return 4;
    }
    fprintf(stderr, GA_TAG "native code initialised (handle 0x%llx)\n", (unsigned long long)g_handle);
    apak_jniEvent(APAK_JNI_EV_AFTER_ONCREATE);

    fprintf(stderr, "[androidrt] lifecycle: onStart\n");
    callHandle("onStartNative");
    fprintf(stderr, "[androidrt] lifecycle: onResume\n");
    callHandle("onResumeNative");
    apak_jniEvent(APAK_JNI_EV_RESUME);

    queue = android_inputQueueCreate();
    apak_devicePanel(&w, &h);
    fprintf(stderr, "[androidrt] lifecycle: window %dx%d\n", w, h);
    android_windowBackend(w, h);
    android_activitySetWindow(&shell, android_currentWindow());
    surface = apak_jniRetain(apak_jniNewInstance("android/view/Surface"));
    memset(a, 0, sizeof a);
    a[0].j = g_handle;
    a[1].l = surface;
    fprintf(stderr, "[androidrt] lifecycle: onSurfaceCreated %dx%d\n", w, h);
    callNative("onSurfaceCreatedNative", surfaceSig, a, NULL);
    a[2].i = 1; /* PixelFormat.RGBA_8888 */
    a[3].i = w;
    a[4].i = h;
    callNative("onSurfaceChangedNative", changedSig, a, NULL);
    if (hasNative("onSurfaceRedrawNeededNative", redrawSig[0])) callNative("onSurfaceRedrawNeededNative", redrawSig, a, NULL);
    if (hasNative("onWindowInsetsChangedNative", insetsSig[0])) callNative("onWindowInsetsChangedNative", insetsSig, a, NULL);
    if (hasNative("onContentRectChangedNative", rectSig[0])) {
        memset(a, 0, sizeof a);
        a[0].j = g_handle;
        a[1].i = 0;
        a[2].i = 0;
        a[3].i = w;
        a[4].i = h;
        callNative("onContentRectChangedNative", rectSig, a, NULL);
    }
    callHandleBool("onWindowFocusChangedNative", 1);

    while (runner->running) {
        int event;
        if (smokeLimit > 0 && ++iteration > smokeLimit) {
            fprintf(stderr, "[androidrt] smoke: %d frames driven, ending run\n", smokeLimit);
            runner_requestExit(runner, 0);
            smokeLimit = 0;
        }
        if (smokeInput && iteration == 4) {
            fprintf(stderr, "[androidrt] smoke: injecting BUTTON_A down/up\n");
            android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BUTTON_A, 0);
            android_inputInjectKey(0, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_UP, AKEYCODE_BUTTON_A, 0);
            smokeInput = 0;
        }
        if (smokeTouch && iteration == 5) {
            fprintf(stderr, "[androidrt] smoke: injecting touch down/up\n");
            android_inputInjectTouch(0, AMOTION_EVENT_ACTION_DOWN, 320.0f, 240.0f, 1);
            android_inputInjectTouch(0, AMOTION_EVENT_ACTION_UP, 320.0f, 240.0f, 1);
            smokeTouch = 0;
        }
        if (queue) deliverInput(queue);
        apak_jniPump();
        event = runner_nextEvent();
        if (event == 4 /* APP_EVENT_EXIT */) runner->running = 0;
        else if (!event) android_pollOnce(16);
    }

    callHandleBool("onWindowFocusChangedNative", 0);
    fprintf(stderr, "[androidrt] lifecycle: onPause\n");
    callHandle("onPauseNative");
    apak_jniEvent(APAK_JNI_EV_PAUSE);
    fprintf(stderr, "[androidrt] lifecycle: onStop\n");
    callHandle("onStopNative");
    fprintf(stderr, "[androidrt] lifecycle: onSurfaceDestroyed\n");
    callHandle("onSurfaceDestroyedNative");
    android_activityClearWindow(&shell, android_currentWindow());
    if (queue) android_inputQueueDestroy(queue);
    apak_jniEvent(APAK_JNI_EV_DESTROY);
    fprintf(stderr, "[androidrt] lifecycle: onDestroy\n");
    callDestroy();
    apak_jniRelease(surface);
    apak_jniRelease(assets);
    return runner->exitCode;
}
