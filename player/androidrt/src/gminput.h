/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
#ifndef ANDROIDRT_GMINPUT_H
#define ANDROIDRT_GMINPUT_H

/* gminput.h — GameMaker's input path without its Java RunnerActivity.
 *
 * RunnerActivity forwards Android input into libyoyo through the static
 * RunnerJNILib natives:
 *
 *   KeyEvent(int type, int keycode, int keychar, int eventSource)
 *   TouchEvent(int type, int index, float x, float y)
 *   registerGamepadConnected(int deviceIndex, int buttonCount, int axisCount)
 *
 * Axis values are polled by the runtime through the static Java method
 * RunnerJNILib.GamepadAxesValues(int deviceIndex)[F. AndroidRT implements
 * that method from the same live controller state its input layer keeps.
 *
 * The dispatch functions below drain the runtime's AInputQueue, exactly as
 * RunnerActivity would have delivered its onKeyDown/onTouchEvent callbacks.
 * Every call goes through the JNIEnv, so a native the runtime registered in
 * JNI_OnLoad (or an exported Java_... wrapper) is what receives it.
 */

#define APAK_GM_ACTIVITY "com/yoyogames/runner/RunnerJNILib"

/* Define the RunnerJNILib Java methods the native library calls back into.
 * Call after apak_jniInit and before Startup. */
void apak_gmDefineClasses(void);

/* Forget which input devices were announced (one run). */
void apak_gmInputReset(void);

/* Announce newly seen input devices to registerGamepadConnected. Safe to
 * call every frame; each device index is announced once. */
int apak_gmInputRegisterGamepads(void);

/* Read the live axes an indexed gamepad reports. Returns the number of
 * floats written (up to cap). */
int apak_gmInputAxes(int deviceIndex, float *values, int cap);

/* Read the runtime's motion state into Process's accelerometer arguments.
 * Returns 1 when a producer has supplied motion data; the Smart Pro has no
 * accelerometer, so this is 0 and the values stay zero there. */
int apak_gmInputAccelerometer(float *x, float *y, float *z);

/* Drain every queued key and touch event into the registered natives.
 * Returns the number of events delivered. */
int apak_gmInputDispatch(void);

#endif /* ANDROIDRT_GMINPUT_H */
