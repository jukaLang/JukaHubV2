/* gamemaker_input_test.c — GameMaker input without a Java RunnerActivity.
 *
 * The runtime side that a real GameMaker APK would normally run is a Java
 * class, RunnerActivity, which forwards Android input to libyoyo. There is no
 * Java VM here, so this probe stands in for those calls the way AndroidRT's
 * gminput.c does: it registers the same RunnerJNILib natives through the
 * JNIEnv table (RegisterNatives), pushes events through AndroidRT's input
 * queue, and checks the native methods receive the queue's values.
 *
 * It also checks the axis path: libyoyo has no axis native. Its native code
 * calls the Java method RunnerJNILib.GamepadAxesValues(I)[F, so the probe
 * calls that method through the JNIEnv table after feeding the input layer
 * axes, and compares the returned float array with what was injected.
 */
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "actbridge.h"
#include "gminput.h"
#include "jni.h"

/* runner.c normally supplies these; this test does not start a runner. */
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

/* JNINativeInterface slots (JNI 1.6 order). */
enum {
    S_GetVersion = 4,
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

typedef int32_t (*FnGetVersion)(void *env);
typedef void *(*FnFindClass)(void *env, const char *name);
typedef int32_t (*FnRegisterNatives)(void *env, void *clazz, const NativeMethodAbi *methods, int32_t n);
typedef void *(*FnGetStaticMethodID)(void *env, void *clazz, const char *name, const char *sig);
typedef void *(*FnCallStaticObjectMethod)(void *env, void *clazz, void *mid, ...);
typedef int32_t (*FnGetArrayLength)(void *env, void *array);
typedef float *(*FnGetFloatArrayElements)(void *env, void *array, int32_t *isCopy);
typedef void (*FnReleaseFloatArrayElements)(void *env, void *array, float *elems, int32_t mode);

static void *g_env;
#define FN(slot, type) ((type)(*(void *const *const *)g_env)[slot])

static int failures;
static void check(int ok, const char *what) {
    printf("%s: %s\n", ok ? "PASS" : "FAIL", what);
    if (!ok) failures++;
}

static int keyCalls, touchCalls, gamepadCalls;
static int keyType, keyCode, keyChar, keySource;
static int touchType, touchIndex;
static float touchX, touchY;
static int gamepadIndex, gamepadButtons, gamepadAxes;

static void keyNative(void *env, void *clazz, int32_t type, int32_t code, int32_t ch, int32_t source) {
    (void)env;
    (void)clazz;
    keyCalls++;
    keyType = type;
    keyCode = code;
    keyChar = ch;
    keySource = source;
}

static void touchNative(void *env, void *clazz, int32_t type, int32_t index, float x, float y) {
    (void)env;
    (void)clazz;
    touchCalls++;
    touchType = type;
    touchIndex = index;
    touchX = x;
    touchY = y;
}

static void gamepadNative(void *env, void *clazz, int32_t index, int32_t buttons, int32_t axes) {
    (void)env;
    (void)clazz;
    gamepadCalls++;
    gamepadIndex = index;
    gamepadButtons = buttons;
    gamepadAxes = axes;
}

int main(void) {
    static ApakJniConfig cfg;
    static const NativeMethodAbi natives[] = {
        { "KeyEvent", "(IIII)V", (void *)keyNative },
        { "TouchEvent", "(IIFF)V", (void *)touchNative },
        { "registerGamepadConnected", "(III)V", (void *)gamepadNative },
    };
    void *clazz, *mid, *array;
    float injected[4] = { -0.5f, 0.25f, 0.75f, -1.0f };
    float returned[4] = { 0 };
    float *data;
    int32_t isCopy = 0;
    int len;

    setvbuf(stdout, NULL, _IONBF, 0);
    cfg.packageName = "com.example.gamemaker";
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
    check(FN(S_GetVersion, FnGetVersion)(g_env) == APAK_JNI_VERSION_1_6, "JNI 1.6 functions are present");

    apak_gmDefineClasses();
    clazz = FN(S_FindClass, FnFindClass)(g_env, "com/yoyogames/runner/RunnerJNILib");
    check(clazz != NULL, "RunnerJNILib exists for the fake Java side");
    check(FN(S_RegisterNatives, FnRegisterNatives)(g_env, clazz, natives, 3) == 0,
          "the libyoyo-shaped input natives register through JNI");

    apak_gmInputReset();
    check(android_inputQueueCreate() != NULL, "the input queue starts");
    android_inputRegisterDevice(7, "Xbox 360 Controller");
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 0, injected[0]);
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 1, injected[1]);
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 2, injected[2]);
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 3, injected[3]);
    /* This is the only queued event left before the next dispatch. */
    apak_gmInputDispatch();

    check(apak_gmInputRegisterGamepads() == 1, "the controller is announced once");
    check(gamepadCalls == 1 && gamepadIndex == 0 && gamepadButtons == 16 && gamepadAxes == 4,
          "registerGamepadConnected gets index/counts from the input layer");

    check(apak_gmInputAxes(0, returned, 4) == 4 &&
              fabsf(returned[0] - injected[0]) < 0.001f &&
              fabsf(returned[1] - injected[1]) < 0.001f &&
              fabsf(returned[2] - injected[2]) < 0.001f &&
              fabsf(returned[3] - injected[3]) < 0.001f,
          "the input layer keeps the controller's live axes");

    mid = FN(S_GetStaticMethodID, FnGetStaticMethodID)(g_env, clazz, "GamepadAxesValues", "(I)[F");
    check(mid != NULL, "RunnerJNILib.GamepadAxesValues(I)[F is implemented");
    array = FN(S_CallStaticObjectMethod, FnCallStaticObjectMethod)(g_env, clazz, mid, 0);
    check(array != NULL, "the runtime can poll GamepadAxesValues from JNI");
    len = array ? FN(S_GetArrayLength, FnGetArrayLength)(g_env, array) : 0;
    data = array ? FN(S_GetFloatArrayElements, FnGetFloatArrayElements)(g_env, array, &isCopy) : NULL;
    check(len == 4 && data != NULL &&
              fabsf(data[0] - injected[0]) < 0.001f &&
              fabsf(data[1] - injected[1]) < 0.001f &&
              fabsf(data[2] - injected[2]) < 0.001f &&
              fabsf(data[3] - injected[3]) < 0.001f,
          "GamepadAxesValues returns the input layer's axis values");
    if (data) FN(S_ReleaseFloatArrayElements, FnReleaseFloatArrayElements)(g_env, array, data, 0);

    /* A controller button goes through KeyEvent(0, 96, 0, SOURCE_GAMEPAD). */
    android_inputInjectKey(7, AINPUT_SOURCE_GAMEPAD, AKEY_EVENT_ACTION_DOWN, AKEYCODE_BUTTON_A, 0);
    check(apak_gmInputDispatch() == 1, "one gamepad button is dispatched");
    check(keyCalls == 1 && keyType == AKEY_EVENT_ACTION_DOWN && keyCode == AKEYCODE_BUTTON_A &&
              keyChar == 0 && keySource == AINPUT_SOURCE_GAMEPAD,
          "KeyEvent receives the button's keycode/action/source");

    /* A real keyboard key carries its character as RunnerActivity does. */
    android_inputInjectKey(9, AINPUT_SOURCE_KEYBOARD, AKEY_EVENT_ACTION_DOWN, 29, 0);
    check(apak_gmInputDispatch() == 1, "one keyboard key is dispatched");
    check(keyCalls == 2 && keyCode == 29 && keyChar == 'a' && keySource == AINPUT_SOURCE_KEYBOARD,
          "KeyEvent receives the typed character for a keyboard key");

    /* The virtual mouse's finger goes through TouchEvent(0, 0, 640, 360). */
    android_inputInjectTouch(1000, AMOTION_EVENT_ACTION_DOWN, 640.0f, 360.0f,
                             AMOTION_EVENT_TOOL_TYPE_FINGER);
    check(apak_gmInputDispatch() == 1, "one virtual-mouse touch is dispatched");
    check(touchCalls == 1 && touchType == AMOTION_EVENT_ACTION_DOWN && touchIndex == 0 &&
              fabsf(touchX - 640.0f) < 0.001f && fabsf(touchY - 360.0f) < 0.001f,
          "TouchEvent receives the pointer's action/index/x/y");

    /* A joystick MotionEvent is not a finger: it must not become a touch. */
    android_inputInjectAxis(7, AINPUT_SOURCE_JOYSTICK, 0, 0.5f);
    check(apak_gmInputDispatch() == 0, "a joystick MOVE is not delivered as a touch");
    check(apak_gmInputAxes(0, returned, 4) == 4 && fabsf(returned[0] - 0.5f) < 0.001f,
          "the joystick MOVE updates the axes GamepadAxesValues returns");

    if (failures) fprintf(stderr, "[gminput] FAILED: %d\n", failures);
    else puts("PASS: every GameMaker input dispatch check passed");
    return failures ? 1 : 0;
}
