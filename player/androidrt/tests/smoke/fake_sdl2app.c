/* fake_sdl2app.c — an SDL2 game's native side for the smoke suite.
 *
 * A real SDL2 APK ships libSDL2.so plus the game's own library, and its
 * Java SDLActivity calls the natives below in this order: nativeSetupJNI,
 * nativeSetScreenResolution, onNativeSurfaceCreated/Changed, then
 * nativeRunMain(library, function, arguments) on its own thread, where
 * nativeRunMain dlopens the library and calls the function it names
 * (SDL_main). This fake exports exactly those symbols and records what
 * arrived, so tests/smoke/sdlapp_test.c can assert the runtime played
 * SDLActivity's side correctly.
 */
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "actbridge.h"

typedef void *jobject;
typedef int32_t jint;
typedef uint8_t jboolean;

enum {
    S_GetStaticMethodID = 113,
    S_CallStaticObjectMethod = 114,
    S_GetStringUTFChars = 169,
    S_ReleaseStringUTFChars = 170,
};

#define FN(env, slot, type) ((type)((*(void *const *const *)(env))[slot]))

struct FakeSdlState {
    int setup, resolutionOk, surfaceCreated, surfaceChanged, ran;
    int width, height;
    int argc;
    char func[32];
    char lib[256];
};

ANDROIDRT_EXPORT struct FakeSdlState fake_sdl_state;

static const char *utf(void *env, jobject s, char *buf, size_t cap) {
    const char *chars;
    if (!s) return "(null)";
    chars = FN(env, S_GetStringUTFChars, const char *(*)(void *, jobject, jboolean *))(env, s, NULL);
    if (!chars) return "(null)";
    snprintf(buf, cap, "%s", chars);
    FN(env, S_ReleaseStringUTFChars, void (*)(void *, jobject, const char *))(env, s, chars);
    return buf;
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_nativeSetupJNI(void *env, jobject cls) {
    (void)env;
    (void)cls;
    fake_sdl_state.setup = 1;
    fprintf(stderr, "[fakesdl2] nativeSetupJNI\n");
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_nativeSetScreenResolution(void *env, jobject cls, jint surfaceW,
                                                                              jint surfaceH, jint deviceW,
                                                                              jint deviceH, float rate) {
    (void)env;
    (void)cls;
    (void)deviceW;
    (void)deviceH;
    fake_sdl_state.width = surfaceW;
    fake_sdl_state.height = surfaceH;
    fake_sdl_state.resolutionOk = surfaceW > 0 && surfaceH > 0 && rate > 0.0f;
    fprintf(stderr, "[fakesdl2] nativeSetScreenResolution %dx%d rate %.0f\n", surfaceW, surfaceH, (double)rate);
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_onNativeSurfaceCreated(void *env, jobject cls) {
    (void)env;
    (void)cls;
    fake_sdl_state.surfaceCreated = 1;
    fprintf(stderr, "[fakesdl2] onNativeSurfaceCreated\n");
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_onNativeSurfaceChanged(void *env, jobject cls) {
    (void)env;
    (void)cls;
    fake_sdl_state.surfaceChanged = 1;
    fprintf(stderr, "[fakesdl2] onNativeSurfaceChanged\n");
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_onNativeSurfaceDestroyed(void *env, jobject cls) {
    (void)env;
    (void)cls;
    fprintf(stderr, "[fakesdl2] onNativeSurfaceDestroyed\n");
}

ANDROIDRT_EXPORT int SDL_main(int argc, char **argv) {
    fake_sdl_state.ran = 1;
    fake_sdl_state.argc = argc;
    fprintf(stderr, "[fakesdl2] SDL_main argc=%d argv0=%s\n", argc, argc > 0 && argv && argv[0] ? argv[0] : "(null)");
    return 0;
}

ANDROIDRT_EXPORT jint Java_org_libsdl_app_SDLActivity_nativeRunMain(void *env, jobject cls, jobject library,
                                                                   jobject function, jobject arguments) {
    char func[32], lib[256], tmp[256];
    void *mid;
    jobject surface;
    (void)arguments;
    /* SDL's own window code asks Java for the Surface exactly this way; the
     * runtime's SDLActivity class must answer it with the window's Surface. */
    mid = FN(env, S_GetStaticMethodID, void *(*)(void *, jobject, const char *, const char *))(
        env, cls, "getNativeSurface", "()Landroid/view/Surface;");
    surface = mid ? FN(env, S_CallStaticObjectMethod, jobject(*)(void *, jobject, void *))(env, cls, mid) : NULL;
    fprintf(stderr, "[fakesdl2] getNativeSurface surface=%s\n", surface ? "yes" : "no");
    snprintf(tmp, sizeof tmp, "%s", utf(env, function, func, sizeof func));
    snprintf(func, sizeof func, "%s", tmp);
    snprintf(tmp, sizeof tmp, "%s", utf(env, library, lib, sizeof lib));
    snprintf(lib, sizeof lib, "%s", tmp);
    snprintf(fake_sdl_state.func, sizeof fake_sdl_state.func, "%s", func);
    snprintf(fake_sdl_state.lib, sizeof fake_sdl_state.lib, "%s", lib);
    fprintf(stderr, "[fakesdl2] nativeRunMain library=%s function=%s\n", lib, func);
    if (strcmp(func, "SDL_main") != 0) {
        fprintf(stderr, "[fakesdl2] unexpected function %s\n", func);
        return 1;
    }
    return SDL_main(1, NULL);
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_onNativeKeyDown(void *env, jobject cls, jint keycode) {
    (void)env;
    (void)cls;
    fprintf(stderr, "[fakesdl2] onNativeKeyDown keycode=%d\n", keycode);
}

ANDROIDRT_EXPORT void Java_org_libsdl_app_SDLActivity_onNativeKeyUp(void *env, jobject cls, jint keycode) {
    (void)env;
    (void)cls;
    fprintf(stderr, "[fakesdl2] onNativeKeyUp keycode=%d\n", keycode);
}
