/* gamemaker_live_test.c — GameMaker input through the real runner loop.
 *
 * gamemaker_input_test.c proves the input natives in isolation. This probe
 * starts runGameMakerActivity itself with fake SDL/EGL libraries, so the same
 * code path an APK takes is exercised: the runtime defines RunnerJNILib's
 * Java methods, libyoyo's JNI_OnLoad registers its natives, gamerunner
 * creates the input queue, registers the Xbox pad, dispatches input, then calls
 * Process. A fake Process reads GamepadAxesValues through JNI and records the
 * accelerometer arguments, so the test sees exactly what the engine's own
 * native would have received.
 *
 * The pad is a standard Xbox 360 controller: A is BTN_SOUTH (0x130) and its
 * axes are the left stick (the game-facing values are the same ones evdev's
 * gamepad mapping injects). Menu toggles the virtual-mouse touch controls;
 * the right stick moves the pointer and A becomes the finger. No physical
 * accelerometer exists on the Smart Pro, so its motion state is zero on the
 * device; this test injects it through the runtime's motion state, exactly as
 * a producer would, and checks Process receives varying values.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h"
#include "eglhost.h"
#include "gminput.h"
#include "jni.h"
#include "sdlhost.h"
#include "virtualmouse.h"

/* The runner's own loop is the subject here; activity.c and surface.c are
 * not linked (they would also define the fake SDL/EGL entry points), so give
 * the shims their expected hooks. */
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

/* ── fake SDL2/EGL: the runner's present layer, without a GPU ───────── */
static char fakeWindowStorage;
static char fakeGlContext;
static int swaps;
static int attrs[APAK_SDL_GL_ATTR_COUNT];

static int setAttribute(int attr, int value) {
    if (attr >= 0 && attr < APAK_SDL_GL_ATTR_COUNT) attrs[attr] = value;
    return 0;
}
static const char *sdlError(void) { return "fake SDL"; }
static ApakSdlWindow *createWindow(const char *title, int x, int y, int w, int h, uint32_t flags) {
    (void)title;
    (void)x;
    (void)y;
    (void)w;
    (void)h;
    (void)flags;
    return (ApakSdlWindow *)&fakeWindowStorage;
}
static ApakSdlGLContext createContext(ApakSdlWindow *window) {
    (void)window;
    return &fakeGlContext;
}
static int makeCurrent(ApakSdlWindow *window, ApakSdlGLContext context) {
    (void)window;
    (void)context;
    return 0;
}
static void swapWindow(ApakSdlWindow *window) {
    (void)window;
    swaps++;
}
static void deleteContext(ApakSdlGLContext context) { (void)context; }
static void destroyWindow(ApakSdlWindow *window) { (void)window; }

int apak_gpuLoad(ApakGpu *g, char *why, size_t cap) {
    (void)why;
    (void)cap;
    memset(g, 0, sizeof *g);
    return APAK_GPU_EGL;
}

int apak_sdlStart(ApakSdl *s, const ApakGpu *g, int stockFirst, char *driver, size_t dcap,
                  char *why, size_t wcap) {
    (void)g;
    (void)stockFirst;
    (void)why;
    (void)wcap;
    memset(s, 0, sizeof *s);
    s->SDL_GL_SetAttribute = setAttribute;
    s->SDL_GetError = sdlError;
    s->SDL_CreateWindow = createWindow;
    s->SDL_GL_CreateContext = createContext;
    s->SDL_GL_MakeCurrent = makeCurrent;
    s->SDL_GL_SwapWindow = swapWindow;
    s->SDL_GL_DeleteContext = deleteContext;
    s->SDL_DestroyWindow = destroyWindow;
    if (driver && dcap) snprintf(driver, dcap, "fake");
    return 1;
}

/* ── JNI slots used by the fake libyoyo and by fake Process ─────────── */
enum {
    S_FindClass = 6,
    S_GetStaticMethodID = 113,
    S_CallStaticObjectMethod = 114,
    S_GetArrayLength = 171,
    S_GetFloatArrayElements = 189,
    S_ReleaseFloatArrayElements = 197,
    S_RegisterNatives = 215,
};

typedef struct {
    const char *name;
    const char *signature;
    void *fnPtr;
} NativeMethodAbi;

typedef void *(*FnFindClass)(void *env, const char *name);
typedef void *(*FnGetStaticMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnCallStaticObjectMethod)(void *env, void *clazz, void *mid, ...);
typedef int32_t (*FnGetArrayLength)(void *env, void *array);
typedef float *(*FnGetFloatArrayElements)(void *env, void *array, int32_t *isCopy);
typedef void (*FnReleaseFloatArrayElements)(void *env, void *array, float *elems, int32_t mode);
typedef int32_t (*FnRegisterNatives)(void *env, void *clazz, const NativeMethodAbi *methods, int32_t n);

static void *g_env;
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

static int failures;
static void check(int ok, const char *what) {
    printf("%s: %s\n", ok ? "PASS" : "FAIL", what);
    if (!ok) failures++;
}

/* Every native call is appended here, so Process's position is checked. */
static char order[32];
static int orderLen;
static void note(char what) {
    if (orderLen < (int)sizeof order - 1) order[orderLen++] = what;
}

static int startupCalls, processCalls, keyCalls, touchCalls, gamepadCalls;
static int keyType, keyCode, keyChar, keySource;
static int touchType, touchIndex;
static int touchTypes[8];
static float touchX, touchY;
static int gamepadIndex, gamepadButtons, gamepadAxes;
static float procAxes[4];
static int procAxisLen;
static float procAccel[3];
static int fakeAlive = 1;

static void startupNative(void *env, void *clazz, void *apk, void *save, void *pkg,
                          int32_t apiLevel, uint16_t useAssets) {
    (void)env;
    (void)clazz;
    (void)apk;
    (void)save;
    (void)pkg;
    (void)useAssets;
    startupCalls++;
    check(apiLevel == 4, "Startup gets GameMaker's Android API level");
    note('S');
}

static void keyNative(void *env, void *clazz, int32_t type, int32_t code, int32_t ch, int32_t source) {
    (void)env;
    (void)clazz;
    keyCalls++;
    keyType = type;
    keyCode = code;
    keyChar = ch;
    keySource = source;
    note('K');
}

static void touchNative(void *env, void *clazz, int32_t type, int32_t index, float x, float y) {
    (void)env;
    (void)clazz;
    if (touchCalls < (int)(sizeof touchTypes / sizeof touchTypes[0])) touchTypes[touchCalls] = type;
    touchCalls++;
    touchType = type;
    touchIndex = index;
    touchX = x;
    touchY = y;
    note('T');
}

static void gamepadNative(void *env, void *clazz, int32_t index, int32_t buttons, int32_t axes) {
    (void)env;
    (void)clazz;
    gamepadCalls++;
    gamepadIndex = index;
    gamepadButtons = buttons;
    gamepadAxes = axes;
    note('G');
}

static int32_t processNative(void *env, void *clazz, int32_t w, int32_t h, float ax, float ay,
                             float az, int32_t keypad, int32_t orientation, float fps) {
    void *cls, *mid, *array;
    int32_t len = 0, isCopy = 0;
    float *data = NULL;
    (void)clazz;
    (void)keypad;
    (void)orientation;

    processCalls++;
    check(w == 1280 && h == 720, "Process gets the panel size");
    check(fabsf(fps - 60.0f) < 0.001f, "Process gets the requested frame rate");
    check(ax == 0.25f && ay == -0.5f && az == 0.75f,
          "Process gets the runtime's live accelerometer state");
    procAccel[0] = ax;
    procAccel[1] = ay;
    procAccel[2] = az;

    cls = FN(S_FindClass, FnFindClass)(env, "com/yoyogames/runner/RunnerJNILib");
    mid = cls ? FN(S_GetStaticMethodID, FnGetStaticMethodID)(env, cls, "GamepadAxesValues", "(I)[F")
              : NULL;
    array = mid ? FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(env, cls, mid, 0) : NULL;
    if (array) {
        len = FN(S_GetArrayLength, FnGetArrayLength)(env, array);
        data = FN(S_GetFloatArrayElements, FnGetFloatArrayElements)(env, array, &isCopy);
        if (data && len >= 4) memcpy(procAxes, data, 4 * sizeof procAxes[0]);
        if (data) FN(S_ReleaseFloatArrayElements, FnReleaseFloatArrayElements)(env, array, data, 0);
    }
    procAxisLen = len;
    check(len == 4 && fabsf(procAxes[0] - 0.5f) < 0.001f &&
              fabsf(procAxes[1] + 0.5f) < 0.001f && fabsf(procAxes[2]) < 0.001f &&
              fabsf(procAxes[3]) < 0.001f,
          "fake Process polls GamepadAxesValues from the live pad state");
    note('P');
    return fakeAlive ? 1 : 0;
}

/* libyoyo's JNI_OnLoad registers the RunnerJNILib natives it calls back
 * into. The runtime calls this from the real gamerunner path, just as
 * System.loadLibrary would have before Startup. */
static int32_t fakeJniOnLoad(void *vm, void *reserved) {
    static const NativeMethodAbi natives[] = {
        { "Startup", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;IC)V", (void *)startupNative },
        { "Process", "(IIFFFIIF)I", (void *)processNative },
        { "KeyEvent", "(IIII)V", (void *)keyNative },
        { "TouchEvent", "(IIFF)V", (void *)touchNative },
        { "registerGamepadConnected", "(III)V", (void *)gamepadNative },
    };
    void *cls;
    (void)vm;
    (void)reserved;
    cls = FN(S_FindClass, FnFindClass)(g_env, "com/yoyogames/runner/RunnerJNILib");
    check(cls != NULL, "RunnerJNILib exists before JNI_OnLoad registers natives");
    if (!cls) return -1;
    check(FN(S_RegisterNatives, FnRegisterNatives)(g_env, cls, natives, 5) == 0,
          "libyoyo's JNI_OnLoad registers its RunnerJNILib natives");
    return APAK_JNI_VERSION_1_6;
}

int main(void) {
    static ApakJniConfig cfg;
    ActivityRunner runner;
    int status;
    float pointerX, pointerY;
    int down;

    setvbuf(stdout, NULL, _IONBF, 0);
    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "com.yoyogames.testgame";
    cfg.activityClass = "com.yoyogames.runner.RunnerActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "game.apk";
    cfg.stagedRoot = ".";
    cfg.libDir = "lib/arm64-v8a";
    cfg.dataRoot = "gm-data";
    cfg.filesDir = "gm-data/files";
    cfg.externalDir = "gm-data/external";
    cfg.obbDir = "gm-data/obb";
    cfg.cacheDir = "gm-data/cache";
    cfg.model = "Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200.0f;
    cfg.sdkVersion = 28;

    apak_jniInit(&cfg);
    g_env = apak_jniMainEnv();
    check(g_env != NULL, "the JNI environment starts");
    if (!g_env) return 1;
    apak_gmDefineClasses();
    check(apak_jniCallOnLoad((void *)fakeJniOnLoad, "libyoyo.so") == APAK_JNI_VERSION_1_6,
          "the real JNI_OnLoad hook registers libyoyo");

    apak_gmInputReset();
    check(android_inputQueueCreate() != NULL, "the runner's input queue starts");
    apak_vmouseInit(1280, 720);
    android_inputRegisterDevice(7, "Xbox 360 Controller");

    /* Xbox 360 pad: BTN_SOUTH is A, the left stick is X/Y. */
    android_inputInjectKey(7, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BUTTON_A, 0);
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 0, 0.5f);
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 1, -0.5f);
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 2, 0.0f);
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 3, 0.0f);

    /* Menu shows the touch controls: the right stick moves, A touches. */
    check(apak_vmouseMenuKey(0x13c, 1) == 1 && apak_vmouseActive(),
          "Menu shows the touch analog stick");
    check(apak_vmouseAxis(0x03, 1.0f) == 1, "the right stick becomes the pointer");
    apak_vmouseTick(1000);
    check(apak_vmouseButton(0x130, 1, 0) == 1, "A becomes the touch finger");
    apak_vmouseTick(1100);
    check(apak_vmouseButton(0x130, 0, 0) == 1, "releasing A lifts the finger");
    check(apak_vmouseMenuKey(0x13c, 1) == 1 && !apak_vmouseActive(),
          "Menu again hides the touch analog stick");
    apak_vmouseOverlayState(&pointerX, &pointerY, NULL, NULL, &down);
    check(pointerX > 0.5f && !down, "the pointer moved and the finger is up");

    /* A physical producer provides motion state (the Smart Pro itself has no
     * accelerometer; this is what a game's producer would pass through). */
    android_inputInjectAccel(0.25f, -0.5f, 0.75f);
    check(android_inputAccelerometer(NULL, NULL, NULL) == 1, "the motion producer is live");

    memset(&runner, 0, sizeof runner);
    runner.running = 1;
    runner.apkPath = "game.apk";
    runner.internalDataPath = "gm-data/files";
    runner.externalDataPath = "gm-data/external";
    runner.stagedRoot = ".";
    runner.mainLib = "libyoyo.so";
    setenv("ANDROIDRT_SMOKE_FRAMES", "1", 1);
    status = runGameMakerActivity(&runner, "libyoyo.so");
    check(status == 1, "the live gamerunner loop exits with Process's status");

    check(startupCalls == 1, "Startup ran once");
    check(gamepadCalls == 1 && gamepadIndex == 0 && gamepadButtons == 16 && gamepadAxes == 4,
          "the real loop announces the Xbox pad");
    check(keyCalls == 1 && keyType == AKEY_EVENT_ACTION_DOWN && keyCode == AKEYCODE_BUTTON_A &&
              keyChar == 0 && keySource == AINPUT_SOURCE_GAMEPAD,
          "the real loop dispatches the Xbox A button before Process");
    check(touchCalls == 3 && touchTypes[0] == AMOTION_EVENT_ACTION_DOWN &&
              touchTypes[1] == AMOTION_EVENT_ACTION_MOVE &&
              touchTypes[2] == AMOTION_EVENT_ACTION_UP && touchIndex == 0 &&
              touchX > 640.0f && fabsf(touchY - 359.5f) < 0.001f,
          "the real loop dispatches the pointer's down/drag/up touches");
    check(processCalls == 1, "the live loop called Process once");
    check(procAxisLen == 4 && procAccel[0] == 0.25f && procAccel[1] == -0.5f &&
              procAccel[2] == 0.75f,
          "Process received the live axes and motion state");
    {
        int i, inputs = 0, processAt = -1;
        for (i = 0; i < orderLen; i++) {
            if (order[i] == 'K' || order[i] == 'T') inputs++;
            if (order[i] == 'P') processAt = i;
        }
        check(orderLen >= 6 && order[0] == 'S' && order[1] == 'G' && processAt == orderLen - 1 &&
                  inputs == 4 && order[2] != 'P',
              "natives observe input before Process, in the runtime's order");
    }
    check(swaps == 1, "the runner swapped the fake GL window once");
    check(attrs[APAK_SDL_GL_CONTEXT_PROFILE_MASK] == APAK_SDL_GL_CONTEXT_PROFILE_ES &&
              attrs[APAK_SDL_GL_CONTEXT_MAJOR_VERSION] == 2,
          "the runner asked for GLES 2.0");

    if (failures) fprintf(stderr, "[gminput-live] FAILED: %d\n", failures);
    else puts("PASS: the live gamerunner path delivered GameMaker input");
    return failures ? 1 : 0;
}
