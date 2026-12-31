/* AndroidRT - proprietary to JukaLang / JukaHub.
 * Licensed only under player/androidrt/LICENSE. Not open source.
 */
/* gamerunner.c — GameMaker's libyoyo.so without its Java RunnerActivity.
 *
 * A GameMaker Android APK is a Java shell (com.yoyogames.runner.RunnerActivity)
 * around one native executable, libyoyo.so. The shell calls the static natives
 * on RunnerJNILib (Startup, Process, canFlip); the engine draws through the
 * GLES context that the shell's GLSurfaceView made current.
 *
 * gmloader-next does the same thing on Linux: it creates an SDL GL window and
 * context, then calls RunnerJNILib.Startup(apk, saveDir, package, 4, 0) and
 * RunnerJNILib.Process(w, h, ...) in a loop, swapping the SDL window when
 * canFlip says the frame is ready. AndroidRT can play that shell in C too:
 *
 *   1. load the firmware's SDL2 and make a fullscreen GLES2 window, exactly
 *      as the SDL-hosted present backend does;
 *   2. build the strings Startup expects and call the exported JNI native
 *      Java_com_yoyogames_runner_RunnerJNILib_Startup through our JNIEnv;
 *   3. drive Process while the engine says the run is still alive, swapping
 *      the window only when canFlip is true (or when the native is absent);
 *   4. close the SDL context on exit. The game's own native statics are
 *      reclaimed by the OS, as Android reclaims an app process.
 *
 * Input from AndroidRT's own layer (evdev, the virtual mouse) is drained
 * before every Process and delivered through the same RunnerJNILib natives
 * RunnerActivity calls: KeyEvent(IIII)V and TouchEvent(IIFF)V. Controller
 * axes are announced through registerGamepadConnected(III)V and polled by
 * the runtime through RunnerJNILib.GamepadAxesValues(I)[F, which this
 * runtime implements from the live input-device state. Process's accelerometer
 * arguments come from the runtime's motion state too: the handheld's panel is
 * fixed and has no accelerometer, so no producer fills them and tilt stays
 * zero on the Smart Pro (a producer such as a host test can vary them).
 */
#define _GNU_SOURCE
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include "actbridge.h"
#include "device.h"
#include "eglhost.h"
#include "gminput.h"
#include "jni.h"
#include "sdlhost.h"

#define GM_ACTIVITY "com/yoyogames/runner/RunnerJNILib"
#define GM_TAG "[androidrt][gamemaker] "

static int envInt(const char *name) {
    const char *v = getenv(name);
    return v && *v ? atoi(v) : 0;
}

static int gmCall(void *env, const char *name, const char *sig, const ApakJValue *args, ApakJValue *ret) {
    return apak_jniCallNative(env ? env : apak_jniMainEnv(), NULL, GM_ACTIVITY, name, sig, args, ret);
}

int runGameMakerActivity(ActivityRunner *runner, const char *libPath) {
    ApakGpu gpu;
    ApakSdl sdl;
    ApakSdlWindow *window = NULL;
    ApakSdlGLContext context = NULL;
    ApakJValue a[9], r;
    ApakJObject *apkArg = NULL, *saveArg = NULL, *packageArg = NULL;
    char why[512] = { 0 }, driver[32] = { 0 };
    int w = 1280, h = 720;
    int smokeLimit = envInt("ANDROIDRT_SMOKE_FRAMES");
    int iteration = 0;
    int status = 0;

    if (!apak_jniEnabled()) {
        fprintf(stderr, GM_TAG "%s is a GameMaker game and needs the Java environment — "
                        "ANDROIDPAK_JNI=off cannot run it\n", libPath);
        return 3;
    }
    apak_gmDefineClasses();
    apak_gmInputReset();
    if (!android_inputQueueCreate())
        fprintf(stderr, GM_TAG "no input queue — keys and touches would not reach the game\n");

    memset(&gpu, 0, sizeof gpu);
    if (!apak_gpuLoad(&gpu, why, sizeof why)) {
        fprintf(stderr, GM_TAG "no usable EGL: %s\n", why);
        return 3;
    }
    memset(&sdl, 0, sizeof sdl);
    if (!apak_sdlStart(&sdl, &gpu, 1, driver, sizeof driver, why, sizeof why)) {
        fprintf(stderr, GM_TAG "the firmware's SDL2 cannot make a GL window: %s\n", why);
        return 3;
    }

    apak_devicePanel(&w, &h);
    sdl.SDL_GL_SetAttribute(APAK_SDL_GL_CONTEXT_PROFILE_MASK, APAK_SDL_GL_CONTEXT_PROFILE_ES);
    sdl.SDL_GL_SetAttribute(APAK_SDL_GL_CONTEXT_MAJOR_VERSION, 2);
    sdl.SDL_GL_SetAttribute(APAK_SDL_GL_CONTEXT_MINOR_VERSION, 0);
    window = sdl.SDL_CreateWindow("GameMaker", 0, 0, w, h,
                                   APAK_SDL_WINDOW_OPENGL | APAK_SDL_WINDOW_FULLSCREEN | APAK_SDL_WINDOW_SHOWN);
    if (!window) {
        fprintf(stderr, GM_TAG "SDL_CreateWindow(%dx%d) failed: %s\n", w, h,
                sdl.SDL_GetError ? sdl.SDL_GetError() : "no SDL error text");
        return 3;
    }
    context = sdl.SDL_GL_CreateContext(window);
    if (!context || sdl.SDL_GL_MakeCurrent(window, context) != 0) {
        fprintf(stderr, GM_TAG "SDL_GL_CreateContext/MakeCurrent failed: %s\n",
                sdl.SDL_GetError ? sdl.SDL_GetError() : "no SDL error text");
        return 3;
    }
    fprintf(stderr, GM_TAG "window %dx%d on SDL driver %s, calling RunnerJNILib.Startup\n", w, h,
            driver[0] ? driver : "?");

    apkArg = apak_jniNewString(runner->apkPath ? runner->apkPath : "");
    saveArg = apak_jniNewString(runner->externalDataPath ? runner->externalDataPath :
                                runner->internalDataPath ? runner->internalDataPath : "");
    packageArg = apak_jniNewString(apak_jniConfig()->packageName ? apak_jniConfig()->packageName : "");
    memset(a, 0, sizeof a);
    a[0].l = apkArg;
    a[1].l = saveArg;
    a[2].l = packageArg;
    a[3].i = 4; /* GameMaker's Android runtime API level (gmloader's value) */
    a[4].c = 0; /* char useAssetManager */
    memset(&r, 0, sizeof r);
    apak_jniEvent(APAK_JNI_EV_BEFORE_ONCREATE);
    if (gmCall(apak_jniMainEnv(), "Startup", "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;IC)V", a, &r) != 0) {
        fprintf(stderr, GM_TAG "%s has no Java_com_yoyogames_runner_RunnerJNILib_Startup — "
                        "not a GameMaker runner library AndroidRT can drive\n", libPath);
        status = 3;
        goto done;
    }
    apak_jniEvent(APAK_JNI_EV_AFTER_ONCREATE);

    for (;;) {
        int canSwap = 1;
        float accelX = 0.0f, accelY = 0.0f, accelZ = 0.0f;

        if (!runner->running || (smokeLimit > 0 && ++iteration > smokeLimit)) break;
        apak_gmInputRegisterGamepads();
        apak_gmInputDispatch();
        apak_gmInputAccelerometer(&accelX, &accelY, &accelZ);
        memset(a, 0, sizeof a);
        a[0].i = w;
        a[1].i = h;
        a[2].f = accelX;
        a[3].f = accelY;
        a[4].f = accelZ;
        a[7].f = 60.0f; /* requested frames per second */
        memset(&r, 0, sizeof r);
        if (gmCall(apak_jniMainEnv(), "Process", "(IIFFFIIF)I", a, &r) != 0) {
            fprintf(stderr, GM_TAG "%s has no Java_com_yoyogames_runner_RunnerJNILib_Process\n", libPath);
            status = 3;
            break;
        }
        status = r.i;
        if (status == 0 || status == 2) break; /* gmloader's quit statuses */

        if (apak_jniHasNative(GM_ACTIVITY, "canFlip", "()C")) {
            memset(&r, 0, sizeof r);
            if (gmCall(apak_jniMainEnv(), "canFlip", "()C", NULL, &r) == 0) canSwap = r.c != 0;
        }
        if (canSwap) sdl.SDL_GL_SwapWindow(window);
        apak_jniPump();
        android_pollOnce(16);
    }
    if (smokeLimit > 0 && iteration > smokeLimit)
        fprintf(stderr, GM_TAG "smoke: %d frames driven, ending run\n", smokeLimit);

done:
    if (context) sdl.SDL_GL_DeleteContext(context);
    if (window) sdl.SDL_DestroyWindow(window);
    apak_jniRelease(apkArg);
    apak_jniRelease(saveArg);
    apak_jniRelease(packageArg);
    fprintf(stderr, GM_TAG "lifecycle: done, exit status %d\n", status);
    return status;
}
