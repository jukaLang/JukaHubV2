/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* actbridge.h — the subset of the Android NDK ABI AndroidRT implements,
 * plus the runner↔shim bridge declared here once for both sides.
 *
 * Field order in ANativeActivity is not style: NDK games access these
 * structs through compiled-in offsets, so the layout must stay
 * byte-compatible with the NDK headers. Do not reorder.
 */
#ifndef JUKAHUB_ACTBRIDGE_H
#define JUKAHUB_ACTBRIDGE_H

#include <stddef.h>
#include <stdint.h>

#define ANDROIDRT_SDK_VERSION 33 /* plays as Android 13: covers GLES3 assets */

/* Symbol export for the runner's game-facing ABI. The runner is built with
 * -fvisibility=hidden and -Wl,--export-dynamic, so exactly these symbols are
 * visible to the bionic loader's dlsym(RTLD_DEFAULT) — the game's liblog /
 * libandroid / libOpenSLES imports bind to the runner itself (one copy of
 * every shim's state). On Windows smoke builds of the fake game this
 * becomes __declspec(dllexport). */
#if defined(_WIN32)
#define ANDROIDRT_EXPORT __declspec(dllexport)
#else
#define ANDROIDRT_EXPORT __attribute__((visibility("default")))
#endif

typedef void ANativeWindow;
typedef void AInputQueue;
typedef void AAssetManager;
typedef void AConfiguration;

/* AInputEvent stays opaque exactly like the NDK: games reach events only
 * through the inputshim.c accessors, so pointer-to-internal keeps games
 * compiled against the real header binary-compatible. */
typedef void AInputEvent;
typedef void ALooper;
/* android/looper.h: return 1 to keep receiving events, 0 to unregister. */
typedef int (*ALooper_callbackFunc)(int fd, int events, void *data);

/* ARect is a value type in the real NDK (four int32s). */
typedef struct ARect {
    int32_t left;
    int32_t top;
    int32_t right;
    int32_t bottom;
} ARect;

/* ANativeActivity — layout fixed by the NDK (android/native_activity.h)
 * up to and including obbPath. */
typedef struct ANativeActivity {
    struct ANativeActivityCallbacks *callbacks;
    void *vm;                     /* JavaVM*  — always NULL here          */
    void *env;                    /* JNIEnv*  — always NULL here          */
    void *clazz;                  /* activity object — NULL here          */
    const char *internalDataPath;
    const char *externalDataPath;
    int32_t sdkVersion;
    void *instance;               /* the game's (glue: struct android_app*) */
    AAssetManager *assetManager;
    const char *obbPath;
    /* Runner-private extension fields: the NDK struct ends at obbPath, the
     * framework allocates it, and games never read past it — so these are
     * free for AndroidRT's own bookkeeping. */
    AInputQueue *inputQueue;
    ANativeWindow *window;
    ARect contentRect;
} ANativeActivity;

typedef struct ANativeActivityCallbacks {
    void (*onStart)(ANativeActivity *activity);
    void (*onResume)(ANativeActivity *activity);
    void *(*onSaveInstanceState)(ANativeActivity *activity, size_t *outSize);
    void (*onPause)(ANativeActivity *activity);
    void (*onStop)(ANativeActivity *activity);
    void (*onDestroy)(ANativeActivity *activity);
    void (*onWindowFocusChanged)(ANativeActivity *activity, int hasFocus);
    void (*onNativeWindowCreated)(ANativeActivity *activity, ANativeWindow *window);
    void (*onNativeWindowResized)(ANativeActivity *activity, ANativeWindow *window);
    void (*onNativeWindowRedrawNeeded)(ANativeActivity *activity, ANativeWindow *window);
    void (*onNativeWindowDestroyed)(ANativeActivity *activity, ANativeWindow *window);
    void (*onInputQueueCreated)(ANativeActivity *activity, AInputQueue *queue);
    void (*onInputQueueDestroyed)(ANativeActivity *activity, AInputQueue *queue);
    void (*onContentRectChanged)(ANativeActivity *activity, const ARect *rect);
    void (*onConfigurationChanged)(ANativeActivity *activity);
    void (*onLowMemory)(ANativeActivity *activity);
} ANativeActivityCallbacks;

/* window WxH helpers, resolved by activity.c from the android shim */
int32_t ANativeWindow_getWidth(ANativeWindow *window);
int32_t ANativeWindow_getHeight(ANativeWindow *window);
/* android/native_window_jni.h: the window behind a Java Surface (the shim
 * answers the runtime's own window; sdlrun.c asks the same way SDL does). */
ANativeWindow *ANativeWindow_fromSurface(void *env, void *surface);

/* Entry point every NativeActivity game exports from lib/<abi>.so. */
typedef void (*ANativeActivity_onCreate_t)(ANativeActivity *activity,
                                           void *savedState,
                                           size_t savedStateSize);


/* The runner's own loop state. */
typedef struct ActivityRunner {
    volatile int running;    /* cleared when the app should stop          */
    int exitCode;            /* filled on shutdown                        */
    const char *stagedRoot;  /* ANDROIDPAK_STAGED                         */
    const char *mainLib;     /* ANDROIDPAK_MAINLIB                        */
    const char *apkPath;     /* ANDROIDPAK_APK                            */
    const char *internalDataPath; /* persistent: <ANDROIDPAK_DATA>/files  */
    const char *externalDataPath; /* persistent: <ANDROIDPAK_DATA>/external */
    const char *obbPath;          /* <ANDROIDPAK_DATA>/obb                */
    int finishOnPrimaryThreadExit; /* NDK glue thread returning means quit */
    int primaryThreadExited;       /* set before waking the framework loop */
} ActivityRunner;

/* ── jnienv.c: the JavaVM / JNIEnv / activity object handed to games
 * (NULL when ANDROIDPAK_JNI=off; see jni.h for the full JNI layer) ───── */
void *apak_jniVM(void);
void *apak_jniEnv(void);
void *apak_jniActivityObject(void);

/* ── androidshim.c: the APK itself as the asset source ────────────────
 * Assets are looked up in the staged assets/ tree first and then read
 * straight out of the APK (ANDROIDPAK_APK) — a game whose assets do not fit
 * the RAM stage still finds them. */
struct ApakZip;
struct ApakZip *android_apkArchive(void);  /* opened once, NULL if unreadable */
/* AssetManager.list(): files AND directories directly under dir (malloc'd). */
size_t android_assetList(const char *dir, char ***names);
void android_assetListFree(char **names, size_t n);

/* ── inputshim.c: the devices behind the events (android.view.InputDevice) */
void android_inputRegisterDevice(int32_t deviceId, const char *name);
int android_inputDeviceIds(int32_t *ids, int cap);
const char *android_inputDeviceName(int32_t deviceId);
/* The current X/Y/RX/RY axes of a registered input device, copied into
 * values (up to cap). Returns the number written; 0 for an unknown device. */
int android_inputDeviceAxes(int32_t deviceId, float *values, int cap);
/* The runtime's motion state. No producer exists on the Smart Pro (it has
 * no accelerometer), so these stay zero there; a producer such as evdev or a
 * host test can supply real values. */
void android_inputInjectAccel(float x, float y, float z);
int android_inputAccelerometer(float *x, float *y, float *z);

/* ── activity.c exports (used by the android shim and the runner) ────── */
/* onFrame is the smoke game's optional per-iteration hook (NULL for real
 * games, which drive their own loop through ALooper_pollAll). */
void runOneActivity(ActivityRunner *runner, void *onCreate, void *onFrame);
void runner_requestExit(ActivityRunner *runner, int code);
/* bionicpthread.c: watch the first bionic thread created during onCreate.
 * Some native games return from android_main without calling finish(). */
void apak_bionicCapturePrimaryThread(ActivityRunner *runner);
void apak_bionicEndPrimaryCapture(void);
void apak_bionicStopWatchingPrimaryThread(void);
/* gameactivity.c: drive an androidx GameActivity game (Minecraft since
 * 1.21.80 and other AGDK titles) through the Java side of GameActivity —
 * initializeNativeCode / onStartNative / onSurfaceCreatedNative ... — the
 * game's own GameActivity C++ glue builds its structs from our answers.
 * Returns the exit status. */
int runGameActivity(ActivityRunner *runner);
/* sdlrun.c: drive an SDL2 game. Its APK starts in org.libsdl.app.SDLActivity,
 * a Java class whose onCreate is the only caller of the game's SDL_main; this
 * runtime plays that Java side (nativeSetupJNI, nativeSetScreenResolution,
 * nativeRunMain on a thread) and hands the game the window's Surface.
 * libPath is the staged main library, funcName "SDL_main" (or "main" when the
 * library exports only that). Returns the exit status. */
int runSdl2Activity(ActivityRunner *runner, const char *libPath, const char *funcName);
/* sdlrun.c: drive an SDL 1.2 game. Its Java side calls
 * SDLActivity.nativeInit(String), implemented by the APK's libsdl_main.so;
 * that native is the only caller of the game's SDL_main. This runtime plays
 * the same Java side (the SDLActivity class, the Surface, the window and the
 * loop) but calls nativeInit instead of SDL2's nativeSetupJNI/nativeRunMain. */
int runSdl1Activity(ActivityRunner *runner, const char *libPath);
/* gamerunner.c: drive GameMaker's libyoyo.so, whose Java RunnerActivity is a
 * shell around the RunnerJNILib natives. The runtime creates an SDL GLES2
 * window and calls Startup/Process itself. Returns the exit status. */
int runGameMakerActivity(ActivityRunner *runner, const char *libPath);
/* godotrun.c: drive a Godot game's libgodot_android.so without its Java shell.
 * Detected by the exported GodotLib natives; the runtime creates the EGL
 * window/context and calls GodotLib.initialize/setup/newcontext/resize/step.
 * Returns the exit status. */
int runGodotActivity(ActivityRunner *runner, const char *libPath);
/* eglpresent.c: the present layer's EGL entry points, for a runner that owns
 * the game's EGL context (godotrun.c). */
void *apak_presentEglProc(const char *name);

/* ── android shim exports (libandroid.so) used by the runner ─────────── */
void android_activityInit(ANativeActivity *activity, ActivityRunner *runner);
void android_activitySetWindow(ANativeActivity *activity, ANativeWindow *window);
void android_activityClearWindow(ANativeActivity *activity, ANativeWindow *window);
ANativeWindow *android_currentWindow(void);
int android_windowFromSurfaceUsed(void);
AAssetManager *android_openAssetManager(const char *stagedRoot);
int android_pollOnce(int ms);
void android_wakeLooper(void);
int android_windowBackend(int width, int height);

/* Device-side input producer (evdev.c): reads /dev/input/event*, translates
 * BTN/ABS evdev codes to Android keycodes/axes (linux/input-event-codes.h)
 * and feeds android_inputInject*. Guarded by JUKAHUB_EVDEV: the device
 * cross build compiles it and only the runner calls this. */
void android_inputStartEvdev(const char *packageName);

/* ── input shim bridge (inputshim.c) ────────────────────────────────── */
AInputQueue *android_inputQueueCreate(void);
void android_inputQueueDestroy(AInputQueue *queue);
int android_inputHasEvents(void);
AInputQueue *android_inputQueueCurrent(void);
void android_inputInjectKey(int32_t deviceId, int32_t source, int32_t action,
                            int32_t keyCode, int32_t repeat);
void android_inputInjectAxis(int32_t deviceId, int32_t source, int32_t axis, float value);
/* A touchscreen event for the virtual mouse (virtualmouse.c): x/y are panel
 * pixels, action is AMOTION_EVENT_ACTION_*, toolType AMOTION_EVENT_TOOL_TYPE_*.
 * It never registers an InputDevice: the pointer is not a gamepad. */
void android_inputInjectTouch(int32_t deviceId, int32_t action, float x, float y, int32_t toolType);
/* Select + L2 in a game: leave the app and open JukaHub's in-game menu. */
void android_inputJukaMenu(void);

/* ── the game-facing input ABI (androidshim.c + inputshim.c exports;
 * values are the NDK's) ───────────────────────────────────────────── */
enum {
    AINPUT_EVENT_TYPE_KEY    = 1,
    AINPUT_EVENT_TYPE_MOTION = 2,
    AINPUT_SOURCE_KEYBOARD = 0x00000101,
    AINPUT_SOURCE_GAMEPAD  = 0x00000401,
    /* SOURCE_CLASS_JOYSTICK (0x10) | 0x01000000, Android's value. It used
     * to be 0x01000101 (keyboard + 0x01000000), which gamepad-aware apps
     * do not recognise as a joystick. */
    AINPUT_SOURCE_JOYSTICK = 0x01000010,
    AINPUT_SOURCE_TOUCHSCREEN = 0x00001001,
    AINPUT_SOURCE_MOUSE = 0x00002002,
    AMOTION_EVENT_ACTION_DOWN = 0,
    AMOTION_EVENT_ACTION_UP = 1,
    AMOTION_EVENT_ACTION_MOVE = 2,
    AMOTION_EVENT_ACTION_CANCEL = 3,
    AMOTION_EVENT_ACTION_OUTSIDE = 4,
    AMOTION_EVENT_TOOL_TYPE_UNKNOWN = 0,
    AMOTION_EVENT_TOOL_TYPE_FINGER = 1,
    AMOTION_EVENT_TOOL_TYPE_MOUSE = 3,
    AKEY_EVENT_ACTION_DOWN = 0,
    AKEY_EVENT_ACTION_UP   = 1,
    AKEYCODE_BACK          = 4,
    AKEYCODE_DPAD_UP       = 19,
    AKEYCODE_DPAD_DOWN     = 20,
    AKEYCODE_DPAD_LEFT     = 21,
    AKEYCODE_DPAD_RIGHT    = 22,
    AKEYCODE_BUTTON_A      = 96,
    AKEYCODE_BUTTON_B      = 97,
    AKEYCODE_BUTTON_X      = 99,
    AKEYCODE_BUTTON_Y      = 100,
    AKEYCODE_BUTTON_L1     = 102,
    AKEYCODE_BUTTON_R1     = 103,
    AKEYCODE_BUTTON_L2     = 104,
    AKEYCODE_BUTTON_R2     = 105,
    AKEYCODE_BUTTON_THUMBL = 106,
    AKEYCODE_BUTTON_THUMBR = 107,
    AKEYCODE_BUTTON_START  = 108,
    AKEYCODE_BUTTON_SELECT = 109,
    AKEYCODE_BUTTON_MODE   = 110,
};

int32_t AInputEvent_getType(const AInputEvent *event);
int32_t AInputEvent_getDeviceId(const AInputEvent *event);
int32_t AInputEvent_getSource(const AInputEvent *event);
int32_t AKeyEvent_getAction(const AInputEvent *event);
int32_t AKeyEvent_getKeyCode(const AInputEvent *event);
int32_t AKeyEvent_getRepeatCount(const AInputEvent *event);
int32_t AKeyEvent_getMetaState(const AInputEvent *event);
int32_t AMotionEvent_getAction(const AInputEvent *event);
size_t AMotionEvent_getPointerCount(const AInputEvent *event);
int32_t AMotionEvent_getPointerId(const AInputEvent *event, size_t pointerIndex);
float AMotionEvent_getAxisValue(const AInputEvent *event, int32_t axis, size_t pointerIndex);
int32_t AMotionEvent_getToolType(const AInputEvent *event, size_t pointerIndex);
float AMotionEvent_getX(const AInputEvent *event, size_t pointerIndex);
float AMotionEvent_getY(const AInputEvent *event, size_t pointerIndex);
float AMotionEvent_getPressure(const AInputEvent *event, size_t pointerIndex);
float AMotionEvent_getSize(const AInputEvent *event, size_t pointerIndex);
int64_t AMotionEvent_getDownTime(const AInputEvent *event);
int64_t AMotionEvent_getEventTime(const AInputEvent *event);
size_t AMotionEvent_getHistorySize(const AInputEvent *event);
int32_t AMotionEvent_getFlags(const AInputEvent *event);
int32_t AMotionEvent_getMetaState(const AInputEvent *event);
int32_t AMotionEvent_getButtonState(const AInputEvent *event);
int32_t AMotionEvent_getActionButton(const AInputEvent *event);
int32_t AMotionEvent_getClassification(const AInputEvent *event);
int32_t AMotionEvent_getEdgeFlags(const AInputEvent *event);
float AMotionEvent_getXPrecision(const AInputEvent *event);
float AMotionEvent_getYPrecision(const AInputEvent *event);

int32_t AInputQueue_getEvent(AInputQueue *queue, AInputEvent **outEvent);
int32_t AInputQueue_hasEvents(AInputQueue *queue);
int32_t AInputQueue_preDispatchEvent(AInputQueue *queue, AInputEvent *event);
void AInputQueue_finishEvent(AInputQueue *queue, AInputEvent *event, int handled);
void AInputQueue_attachLooper(AInputQueue *queue, ALooper *looper, int ident,
                              ALooper_callbackFunc callback, void *data);
void AInputQueue_detachLooper(AInputQueue *queue);

/* ALooper (looper.c) — the NDK API. */
#define ALOOPER_PREPARE_ALLOW_NON_CALLBACKS 1
ALooper *ALooper_forThread(void);
ALooper *ALooper_prepare(int opts);
void ALooper_acquire(ALooper *looper);
void ALooper_release(ALooper *looper);
void ALooper_wake(ALooper *looper);
int ALooper_addFd(ALooper *looper, int fd, int ident, int events, ALooper_callbackFunc callback, void *data);
int ALooper_removeFd(ALooper *looper, int fd);
int ALooper_pollOnce(int timeoutMs, int *outFd, int *outEvents, void **outData);
int ALooper_pollAll(int timeoutMs, int *outFd, int *outEvents, void **outData);

#endif /* JUKAHUB_ACTBRIDGE_H */
