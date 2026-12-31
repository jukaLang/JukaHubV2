/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* activity.c — the NativeActivity lifecycle driver.
 *
 * After runner.c has loaded the game's library and resolved
 * ANativeActivity_onCreate, this file owns everything that pretends to be
 * the Android framework: the ANativeActivity struct, callback ordering and
 * the main-thread loop around it.
 *
 * The callbacks table follows the NDK contract: the framework hands the game
 * a zeroed ANativeActivityCallbacks and the game fills in what it wants —
 * android_native_app_glue writes INTO activity->callbacks, others replace
 * the pointer. Either way dispatch goes through activity->callbacks, a NULL
 * entry is skipped, and the runner's own plumbing (the shim's current
 * window, the trace lines in the launch log) never depends on the table.
 *
 * Order, as Android's NativeActivity drives it:
 *   onCreate(savedState=NULL) → onStart → onResume → onInputQueueCreated →
 *   onNativeWindowCreated → onWindowFocusChanged(1) → ... game runs ... →
 *   onWindowFocusChanged(0) → onPause → onSaveInstanceState → onStop →
 *   onNativeWindowDestroyed → onInputQueueDestroyed → onDestroy
 * With the glue each callback blocks until the game thread has consumed the
 * matching APP_CMD_*, which is why looper.c must poll real fds.
 */

#define _POSIX_C_SOURCE 200809L
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "actbridge.h"
#include "device.h"
#include "jni.h"

/* Smoke hooks (host tests only; unset on the device):
 *   ANDROIDRT_SMOKE_FRAMES=N  end the run after N loop iterations;
 *   ANDROIDRT_SMOKE_INPUT=1   inject BUTTON_A down/up after the window is up,
 *                             through the same producer hooks evdev.c feeds. */

#define APP_EVENT_WINDOW_CREATE  1
#define APP_EVENT_WINDOW_RESIZE  2
#define APP_EVENT_WINDOW_DESTROY 3
#define APP_EVENT_EXIT           4

/* ── runner→main-loop queue ──────────────────────────────────────────── */

struct RunnerEvent {
    int event;
    struct RunnerEvent *next;
};

static struct {
    pthread_mutex_t lock;
    struct RunnerEvent *head, *tail;
} g_events = { PTHREAD_MUTEX_INITIALIZER, NULL, NULL };

static void runner_post(int event) {
    struct RunnerEvent *e = (struct RunnerEvent *)malloc(sizeof(*e));
    if (!e) return;
    e->event = event;
    e->next = NULL;
    pthread_mutex_lock(&g_events.lock);
    if (g_events.tail) g_events.tail->next = e;
    else g_events.head = e;
    g_events.tail = e;
    pthread_mutex_unlock(&g_events.lock);
    android_wakeLooper();
}

static int runner_poll(void) {
    int event = 0;
    pthread_mutex_lock(&g_events.lock);
    if (g_events.head) {
        struct RunnerEvent *e = g_events.head;
        g_events.head = e->next;
        if (!g_events.head) g_events.tail = NULL;
        event = e->event;
        free(e);
    }
    pthread_mutex_unlock(&g_events.lock);
    return event;
}

/* The GameActivity bridge (gameactivity.c) runs its own loop on this queue. */
int runner_nextEvent(void);
int runner_nextEvent(void) { return runner_poll(); }

/* ── dispatch ────────────────────────────────────────────────────────── */

/* The framework-owned table the game fills in (zeroed, like Android's). */
static ANativeActivityCallbacks g_callbacks;
static const ANativeActivityCallbacks g_none;

static const ANativeActivityCallbacks *cbs(const ANativeActivity *a) {
    return a->callbacks ? a->callbacks : &g_none;
}

static void trace(const char *what) { fprintf(stderr, "[androidrt] lifecycle: %s\n", what); }

static void deliverWindowCreated(ANativeActivity *activity, ANativeWindow *window) {
    if (!window) return;
    android_activitySetWindow(activity, window); /* plumbing first, always */
    fprintf(stderr, "[androidrt] lifecycle: onNativeWindowCreated %dx%d\n", ANativeWindow_getWidth(window),
            ANativeWindow_getHeight(window));
    if (cbs(activity)->onNativeWindowCreated) cbs(activity)->onNativeWindowCreated(activity, window);
    activity->contentRect.left = 0;
    activity->contentRect.top = 0;
    activity->contentRect.right = ANativeWindow_getWidth(window);
    activity->contentRect.bottom = ANativeWindow_getHeight(window);
    if (cbs(activity)->onContentRectChanged) cbs(activity)->onContentRectChanged(activity, &activity->contentRect);
}

/* Android posts APP_CMD_WINDOW_REDRAW_NEEDED for a live surface, and a
 * NativeActivity app renders on it (Slint's window adapter draws exactly
 * here). The runner is the framework: with the window up and focused it asks
 * for a frame at the display rate, which is what the framework's VSYNC does
 * on a device. */
static void deliverRedraw(ANativeActivity *activity) {
    ANativeWindow *w = android_currentWindow();
    if (!w) return;
    if (cbs(activity)->onNativeWindowRedrawNeeded) cbs(activity)->onNativeWindowRedrawNeeded(activity, w);
}

/* ── an app whose lifecycle callback never returns ─────────────────────
 * A NativeActivity app normally hands its loop to its own thread and returns
 * from onCreate/onStart, so the framework thread goes on to deliver onResume
 * and the window. Some titles run the whole loop inside a callback instead:
 * Penguin Dash's Rust entry blocks in onStart. The framework thread is then
 * inside the app's code forever, the window the loop would have created never
 * exists, and the app waits for a surface that cannot arrive — a hang, which
 * this runtime must not do. (On a device that pattern is an ANR; the app never
 * gets a window there at all.)
 *
 * The helper below stands in for the framework from its own thread: if the
 * main thread is still inside a lifecycle callback after 500 ms, it creates the
 * surface and delivers onNativeWindowCreated + focus once. Apps that return
 * from their callbacks reach the loop first and set g_loopStarted, and the
 * helper exits without doing anything — their order (resume, input queue,
 * window, focus) is unchanged.
 */
static pthread_mutex_t g_windowLock = PTHREAD_MUTEX_INITIALIZER;
static int g_loopStarted, g_windowDelivered, g_focused, g_resumed, g_inputQueueDelivered;
static AInputQueue *g_queue;

static void deliverResumeOnce(ANativeActivity *activity) {
    if (g_resumed) return;
    g_resumed = 1;
    trace("onResume");
    if (cbs(activity)->onResume) cbs(activity)->onResume(activity);
    apak_jniEvent(APAK_JNI_EV_RESUME);
}

/* The queue exists before the window, the order the glue relies on (it attaches
 * the queue to its looper when APP_CMD_INPUT_CHANGED arrives). */
static void deliverInputQueueOnce(ANativeActivity *activity) {
    if (g_inputQueueDelivered) return;
    g_inputQueueDelivered = 1;
    g_queue = android_inputQueueCreate();
    if (!g_queue) return;
    activity->inputQueue = g_queue;
    trace("onInputQueueCreated");
    if (cbs(activity)->onInputQueueCreated) cbs(activity)->onInputQueueCreated(activity, g_queue);
}

static void deliverWindowOnce(ANativeActivity *activity) {
    pthread_mutex_lock(&g_windowLock);
    if (g_windowDelivered) {
        pthread_mutex_unlock(&g_windowLock);
        return;
    }
    g_windowDelivered = 1;
    pthread_mutex_unlock(&g_windowLock);
    deliverWindowCreated(activity, android_currentWindow());
}

static void deliverFocusOnce(ANativeActivity *activity) {
    if (g_focused) return;
    g_focused = 1;
    trace("onWindowFocusChanged(1)");
    if (cbs(activity)->onWindowFocusChanged) cbs(activity)->onWindowFocusChanged(activity, 1);
}

struct EarlyPresent {
    ANativeActivity *activity;
    ActivityRunner *runner;
};

static void *blockedLifecycleThread(void *arg) {
    struct EarlyPresent *p = (struct EarlyPresent *)arg;
    ANativeActivity *activity = p->activity;
    struct timespec step = {0, 10 * 1000 * 1000};
    int i, started, done;
    /* 2 s, not 500 ms: the ordinary path reaches the loop well inside this even
     * under qemu, so an app that is merely slow never sees a callback arrive
     * from this thread. Only an app whose callback has not returned after two
     * seconds — the hang this exists to prevent — gets the takeover. */
    for (i = 0; i < 200; i++) {
        pthread_mutex_lock(&g_windowLock);
        started = g_loopStarted;
        pthread_mutex_unlock(&g_windowLock);
        if (started) return NULL;
        nanosleep(&step, NULL);
    }
    pthread_mutex_lock(&g_windowLock);
    started = g_loopStarted;
    done = g_windowDelivered;
    pthread_mutex_unlock(&g_windowLock);
    if (started) return NULL;
    if (done)
        fprintf(stderr,
                "[androidrt] lifecycle: the app is still inside a lifecycle callback after 2 s — "
                "the surface exists; the framework keeps ticking it from here so it can draw\n");
    else
        fprintf(stderr,
                "[androidrt] lifecycle: the app is still inside a lifecycle callback after 2 s — "
                "the surface is created and delivered from the framework thread so it can draw\n");
    deliverWindowOnce(activity);
    deliverFocusOnce(activity);

    /* The main thread is inside the app's own loop, so the framework work that
     * would normally follow the lifecycle — the display's frame tick and Java
     * callbacks posted to the main thread — happens here instead, until the
     * app unwinds (or the loop below takes over, if it ever does). This is the
     * same redraw pump the main loop runs at ~60 Hz. */
    {
        struct timespec tick = {0, 16 * 1000 * 1000};
        while (__atomic_load_n(&p->runner->running, __ATOMIC_ACQUIRE)) {
            pthread_mutex_lock(&g_windowLock);
            started = g_loopStarted;
            pthread_mutex_unlock(&g_windowLock);
            if (started || !android_currentWindow()) break;
            apak_jniPump();
            deliverRedraw(activity);
            nanosleep(&tick, NULL);
        }
    }
    return NULL;
}

static int64_t monoMs(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (int64_t)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

static void deliverWindowDestroyed(ANativeActivity *activity, ANativeWindow *window) {
    if (!window) return;
    trace("onNativeWindowDestroyed");
    if (cbs(activity)->onNativeWindowDestroyed) cbs(activity)->onNativeWindowDestroyed(activity, window);
    android_activityClearWindow(activity, window);
}

static int envInt(const char *name) {
    const char *v = getenv(name);
    return v && *v ? atoi(v) : 0;
}

void runOneActivity(ActivityRunner *runner, void *onCreateVoid, void *onFrameVoid) {
    typedef void (*frame_hook_t)(ANativeActivity *);
    ANativeActivity_onCreate_t onCreate = (ANativeActivity_onCreate_t)onCreateVoid;
    frame_hook_t onFrame = (frame_hook_t)onFrameVoid;
    int smokeLimit = envInt("ANDROIDRT_SMOKE_FRAMES");
    int smokeInput = envInt("ANDROIDRT_SMOKE_INPUT");
    int iteration = 0;
    ANativeActivity activity;
    int winW = 1280, winH = 720;

    /* Android's UI thread already owns an ALooper before NativeActivity's
     * onCreate. Rust's android-activity and other NDK glue query it with
     * ALooper_forThread during onCreate and abort when it is absent. */
    if (!ALooper_prepare(ALOOPER_PREPARE_ALLOW_NON_CALLBACKS)) {
        fprintf(stderr, "[androidrt] lifecycle: could not prepare the main thread looper\n");
        runner->exitCode = 3;
        return;
    }

    memset(&g_callbacks, 0, sizeof g_callbacks);
    memset(&activity, 0, sizeof(activity));
    activity.callbacks = &g_callbacks;
    /* No JVM in Tier 1, but a JNI environment (jnienv.c): the activity
     * object is the manifest's activity class (or a class pack's), and every
     * Java member nobody implements answers with a default and a log line
     * (ANDROIDPAK_JNI=off restores NULL). */
    activity.vm = apak_jniVM();
    activity.env = apak_jniEnv();
    activity.clazz = apak_jniActivityObject();
    activity.internalDataPath = runner->internalDataPath ? runner->internalDataPath : runner->stagedRoot;
    activity.externalDataPath = runner->externalDataPath ? runner->externalDataPath : runner->stagedRoot;
    activity.sdkVersion = ANDROIDRT_SDK_VERSION;
    activity.instance = NULL; /* the game's own pointer slot */
    activity.assetManager = android_openAssetManager(runner->stagedRoot);
    activity.obbPath = runner->obbPath ? runner->obbPath : "";

    android_activityInit(&activity, runner);

    /* The surface exists before the app's code runs, and a helper thread can
     * deliver it if a lifecycle callback never returns (see the note above).
     * Android's own order still holds: the *callbacks* arrive after resume. */
    apak_devicePanel(&winW, &winH); /* ANDROIDRT_WINDOW, ANDROIDPAK_PANEL, the measured panel */
    android_windowBackend(winW, winH);
    pthread_mutex_lock(&g_windowLock);
    g_loopStarted = g_windowDelivered = g_focused = g_resumed = g_inputQueueDelivered = 0;
    g_queue = NULL;
    pthread_mutex_unlock(&g_windowLock);
    {
        static struct EarlyPresent early; /* one activity per process, as on a device */
        pthread_t helper;
        early.activity = &activity;
        early.runner = runner;
        if (pthread_create(&helper, NULL, blockedLifecycleThread, &early) == 0) pthread_detach(helper);
    }

    apak_jniEvent(APAK_JNI_EV_BEFORE_ONCREATE);
    trace("onCreate");
#if defined(__linux__)
    if (runner->finishOnPrimaryThreadExit) apak_bionicCapturePrimaryThread(runner);
#endif
    onCreate(&activity, NULL, 0);
#if defined(__linux__)
    if (runner->finishOnPrimaryThreadExit) apak_bionicEndPrimaryCapture();
#endif
    apak_jniExceptionReport(activity.env, "onCreate");
    apak_jniEvent(APAK_JNI_EV_AFTER_ONCREATE);

    /* The surface is handed over before onStart: a NativeActivity's window
     * object exists by then (it is created with the activity; the platform only
     * defers the *callback*), and a glue that reports "resumed" from this point
     * on — android-activity does — otherwise tells the app it is ready while the
     * window it reads is still null, which is how a title ends up calling
     * eglCreateWindowSurface(display, config, NULL): a real driver refuses that
     * with EGL_BAD_NATIVE_WINDOW. Delivering it first makes the app's own
     * resumed/window state agree with the surface the runtime owns. */
    deliverWindowOnce(&activity);
    trace("onStart");
    if (cbs(&activity)->onStart) cbs(&activity)->onStart(&activity);
    deliverResumeOnce(&activity);
    deliverInputQueueOnce(&activity);

    fprintf(stderr, "[androidrt] lifecycle: window %dx%d\n", winW, winH);
    runner_post(APP_EVENT_WINDOW_CREATE);

    pthread_mutex_lock(&g_windowLock);
    g_loopStarted = 1;
    pthread_mutex_unlock(&g_windowLock);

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
        apak_jniPump(); /* Java-side callbacks posted to the main thread */
        {
            static int64_t nextRedraw;
            static int redrawAnnounced;
            int64_t now = monoMs();
            if (g_focused && android_currentWindow() && now >= nextRedraw) {
                if (!redrawAnnounced) {
                    trace("onNativeWindowRedrawNeeded (the runner asks for a frame at ~60 Hz)");
                    redrawAnnounced = 1;
                }
                nextRedraw = now + 16;
                deliverRedraw(&activity);
            }
        }
        event = runner_poll();
        switch (event) {
            case APP_EVENT_WINDOW_CREATE:
                deliverWindowOnce(&activity);
                deliverFocusOnce(&activity);
                break;
            case APP_EVENT_WINDOW_RESIZE:
                if (cbs(&activity)->onNativeWindowResized)
                    cbs(&activity)->onNativeWindowResized(&activity, android_currentWindow());
                break;
            case APP_EVENT_WINDOW_DESTROY:
                deliverWindowDestroyed(&activity, android_currentWindow());
                break;
            case APP_EVENT_EXIT:
                runner->running = 0;
                break;
            default:
                /* Nothing for the framework thread to do: sleep until woken
                 * (finish, a window event) or the next smoke tick. */
                android_pollOnce(16);
                break;
        }
        if (onFrame) onFrame(&activity);
    }

#if defined(__linux__)
    if (runner->finishOnPrimaryThreadExit) apak_bionicStopWatchingPrimaryThread();
#endif
    if (__atomic_load_n(&runner->primaryThreadExited, __ATOMIC_ACQUIRE)) {
        /* The game's android_main has returned. NDK glue lifecycle callbacks
         * post commands to that thread and wait for it, so calling them now
         * would hang forever. The runner exits and the OS reclaims resources. */
        fprintf(stderr, "[androidrt] lifecycle: game thread ended; returning to launcher\n");
        return;
    }

    if (g_focused) {
        trace("onWindowFocusChanged(0)");
        if (cbs(&activity)->onWindowFocusChanged) cbs(&activity)->onWindowFocusChanged(&activity, 0);
    }
    if (onFrame) onFrame(&activity); /* final frame */
    trace("onPause");
    if (cbs(&activity)->onPause) cbs(&activity)->onPause(&activity);
    apak_jniEvent(APAK_JNI_EV_PAUSE);
    if (cbs(&activity)->onSaveInstanceState) {
        size_t size = 0;
        void *saved = cbs(&activity)->onSaveInstanceState(&activity, &size);
        free(saved); /* no process restarts to hand it back to */
    }
    trace("onStop");
    if (cbs(&activity)->onStop) cbs(&activity)->onStop(&activity);
    deliverWindowDestroyed(&activity, android_currentWindow());
    if (activity.inputQueue) {
        trace("onInputQueueDestroyed");
        if (cbs(&activity)->onInputQueueDestroyed) cbs(&activity)->onInputQueueDestroyed(&activity, activity.inputQueue);
        android_inputQueueDestroy(activity.inputQueue);
        activity.inputQueue = NULL;
    }
    apak_jniEvent(APAK_JNI_EV_DESTROY);
    trace("onDestroy");
    if (cbs(&activity)->onDestroy) cbs(&activity)->onDestroy(&activity);
}

/* ANativeActivity_finish (androidshim.c), the smoke frame limit and the
 * runner's own shutdown all end the run here. */
void runner_requestExit(ActivityRunner *runner, int code) {
    if (runner) {
        runner->exitCode = code;
        runner_post(APP_EVENT_EXIT);
    }
}
