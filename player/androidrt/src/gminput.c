/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* gminput.c — see gminput.h.
 *
 * libyoyo's input natives are the same ones gmloader-next resolves:
 *   Java_com_yoyogames_runner_RunnerJNILib_KeyEvent
 *   Java_com_yoyogames_runner_RunnerJNILib_TouchEvent
 *   Java_com_yoyogames_runner_RunnerJNILib_registerGamepadConnected
 * They are called through apak_jniCallNative, which consults the runtime's
 * RegisterNatives table before any exported Java_... wrapper.
 *
 * Android's KeyEvent action is already GameMaker's event type (0 down,
 * 1 up); Android's MotionEvent action is its touch type (0 down, 1 up,
 * 2 move). The key character is the Unicode character RunnerActivity gets
 * from KeyEvent.getUnicodeChar(): 0 for a gamepad button, the typed
 * character for a keyboard.
 */
#define _GNU_SOURCE
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "actbridge.h"
#include "gminput.h"
#include "jni.h"

#define GM_GAMEPADS 16
#define GM_AXES 4

static int32_t g_deviceIds[GM_GAMEPADS];
static int g_deviceCount;

/* ── key characters (KeyEvent.getUnicodeChar's useful subset) ─────────── */

static int gmKeyChar(int keyCode, int source) {
    if (source != AINPUT_SOURCE_KEYBOARD) return 0;
    if (keyCode >= 29 && keyCode <= 54) return 'a' + (keyCode - 29); /* A..Z */
    if (keyCode >= 7 && keyCode <= 16) return '0' + (keyCode - 7);   /* 0..9 */
    switch (keyCode) {
        case 62: return ' ';    /* AKEYCODE_SPACE */
        case 61: return '\t';   /* AKEYCODE_TAB */
        case 66: return '\n';   /* AKEYCODE_ENTER */
        case 67: return '\b';   /* AKEYCODE_DEL */
        case 111: return 27;    /* AKEYCODE_ESCAPE */
        default: return 0;
    }
}

/* ── RunnerJNILib.GamepadAxesValues(I)[F ────────────────────────────── */

static void gmAxes(ApakJCall *c) {
    float values[GM_AXES];
    int n, len = 0;
    char type = 0;
    float *data;
    ApakJObject *array;
    int index = c->nargs > 0 ? c->args[0].i : 0;

    memset(values, 0, sizeof values);
    n = apak_gmInputAxes(index, values, GM_AXES);
    array = apak_jniNewArray('F', n, NULL);
    if (!array) return;
    data = (float *)apak_jniArrayData(array, &len, &type);
    if (data && type == 'F' && len >= n)
        memcpy(data, values, (size_t)n * sizeof values[0]);
    c->ret.l = array;
}

void apak_gmDefineClasses(void) {
    static const ApakJMethodDef methods[] = {
        { "GamepadAxesValues", "(I)[F", 1, gmAxes },
        { NULL, NULL, 0, NULL },
    };
    static const ApakJClassDef def = {
        APAK_GM_ACTIVITY, "java/lang/Object", methods, NULL,
    };
    apak_jniDefine(&def);
}

/* ── input-layer state ──────────────────────────────────────────────── */

void apak_gmInputReset(void) {
    memset(g_deviceIds, 0, sizeof g_deviceIds);
    g_deviceCount = 0;
}

int apak_gmInputRegisterGamepads(void) {
    int32_t ids[GM_GAMEPADS];
    int n = android_inputDeviceIds(ids, GM_GAMEPADS);
    int i, j, announced = 0;

    for (i = 0; i < n; i++) {
        for (j = 0; j < g_deviceCount; j++)
            if (g_deviceIds[j] == ids[i]) break;
        if (j < g_deviceCount) continue;
        if (g_deviceCount >= GM_GAMEPADS) break;
        {
            int index = g_deviceCount++;
            ApakJValue a[3];
            memset(a, 0, sizeof a);
            g_deviceIds[index] = ids[i];
            a[0].i = index;
            a[1].i = 16; /* GameMaker's standard gamepad button count */
            a[2].i = GM_AXES;
            if (apak_jniCallNative(apak_jniMainEnv(), NULL, APAK_GM_ACTIVITY,
                                   "registerGamepadConnected", "(III)V", a, NULL) == 0)
                announced++;
        }
    }
    return announced;
}

int apak_gmInputAccelerometer(float *x, float *y, float *z) {
    return android_inputAccelerometer(x, y, z);
}

int apak_gmInputAxes(int deviceIndex, float *values, int cap) {
    int32_t id;
    if (!values || cap <= 0 || deviceIndex < 0 || deviceIndex >= g_deviceCount) return 0;
    if (cap > GM_AXES) cap = GM_AXES;
    id = g_deviceIds[deviceIndex];
    return android_inputDeviceAxes(id, values, cap);
}

/* ── RunnerJNILib.KeyEvent / TouchEvent ─────────────────────────────── */

int apak_gmInputDispatch(void) {
    AInputQueue *queue = android_inputQueueCurrent();
    AInputEvent *ev = NULL;
    int delivered = 0;

    if (!queue || !AInputQueue_hasEvents(queue)) return 0;
    while (AInputQueue_getEvent(queue, &ev) >= 0 && ev) {
        int type = AInputEvent_getType(ev);
        ApakJValue a[4];
        memset(a, 0, sizeof a);
        if (type == AINPUT_EVENT_TYPE_KEY) {
            int action = AKeyEvent_getAction(ev);
            int keyCode = AKeyEvent_getKeyCode(ev);
            int source = AInputEvent_getSource(ev);
            a[0].i = action;
            a[1].i = keyCode;
            a[2].i = gmKeyChar(keyCode, source);
            a[3].i = source;
            if (apak_jniCallNative(apak_jniMainEnv(), NULL, APAK_GM_ACTIVITY,
                                   "KeyEvent", "(IIII)V", a, NULL) == 0)
                delivered++;
        } else if (type == AINPUT_EVENT_TYPE_MOTION &&
                   AInputEvent_getSource(ev) == AINPUT_SOURCE_TOUCHSCREEN) {
            int action = AMotionEvent_getAction(ev);
            float x = AMotionEvent_getX(ev, 0);
            float y = AMotionEvent_getY(ev, 0);
            a[0].i = action;
            a[1].i = 0; /* the pointer index RunnerActivity passes */
            a[2].f = x;
            a[3].f = y;
            if (apak_jniCallNative(apak_jniMainEnv(), NULL, APAK_GM_ACTIVITY,
                                   "TouchEvent", "(IIFF)V", a, NULL) == 0)
                delivered++;
        }
        /* A joystick MotionEvent is not a touch: GameMaker reads those
         * axes through GamepadAxesValues above. */
        AInputQueue_finishEvent(queue, ev, 1);
        ev = NULL;
    }
    return delivered;
}
