/* sdlapp_test.c — the SDL2 driver (src/sdlrun.c) on the host.
 *
 * An SDL2 APK's manifest activity extends org.libsdl.app.SDLActivity, whose
 * Java onCreate is the only caller of the game's SDL_main; the runtime has
 * no bytecode, so it plays that Java side itself. This test loads a fake
 * SDL2 game (fake_sdl2app.c) and drives the real driver: it must define
 * SDLActivity, answer the glue's natives in SDLActivity's order, hand SDL a
 * Surface for the window, and run SDL_main on a thread of its own. Every
 * check prints PASS or FAIL; the exit status is 0 only when all passed.
 */
#include <dlfcn.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>

#include "actbridge.h"
#include "jni.h"

/* Android shim hooks this program does not need. */
void runner_requestExit(ActivityRunner *runner, int code) {
    if (runner) {
        runner->exitCode = code;
        runner->running = 0;
    }
}
int android_surfaceProbe(int width, int height, int *works) {
    (void)width;
    (void)height;
    if (works) *works = 0;
    return 0;
}

struct FakeSdlState {
    int setup, resolutionOk, surfaceCreated, surfaceChanged, ran;
    int width, height;
    int argc;
    char func[32];
    char lib[256];
};

static int failures;
static void check(int ok, const char *what, const char *detail) {
    if (ok) {
        printf("PASS: %s\n", what);
    } else {
        printf("FAIL: %s%s%s\n", what, detail ? " — " : "", detail ? detail : "");
        failures++;
    }
}

static void *g_fake;
static void *fakeSymbol(const char *name) { return dlsym(g_fake, name); }
static void *hostSymbol(const char *name) { return dlsym(RTLD_DEFAULT, name); }

int main(int argc, char **argv) {
    static ApakJniConfig cfg;
    ActivityRunner runner;
    struct FakeSdlState *state;
    const char *lib = argc > 1 ? argv[1] : "./libfake_sdl2app.so";
    const char *root = getenv("ANDROIDPAK_SDL_TEST_ROOT");
    char files[1024], external[1024], cache[1024];
    int rc;

    if (!root || !*root) root = "sdltest-data";
    snprintf(files, sizeof files, "%s/files", root);
    snprintf(external, sizeof external, "%s/external", root);
    snprintf(cache, sizeof cache, "%s/cache", root);
    mkdir(root, 0755);
    mkdir(files, 0755);
    mkdir(external, 0755);
    mkdir(cache, 0755);

    g_fake = dlopen(lib, RTLD_NOW | RTLD_GLOBAL);
    if (!g_fake) {
        printf("FAIL: cannot load %s — %s\n", lib, dlerror());
        return 1;
    }
    state = (struct FakeSdlState *)fakeSymbol("fake_sdl_state");
    if (!state) {
        printf("FAIL: %s exports no fake_sdl_state\n", lib);
        return 1;
    }

    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "com.example.sdl2app";
    cfg.activityClass = "com/example/sdl2app/MainActivity";
    cfg.versionName = "1.0";
    cfg.apkPath = "";
    cfg.stagedRoot = root;
    cfg.libDir = root;
    cfg.dataRoot = root;
    cfg.filesDir = files;
    cfg.externalDir = external;
    cfg.obbDir = external;
    cfg.cacheDir = cache;
    cfg.model = "TrimUI Smart Pro";
    cfg.board = "tg5040";
    cfg.panelW = 1280;
    cfg.panelH = 720;
    cfg.dpi = 200;
    cfg.sdkVersion = 28;
    cfg.resolveSymbol = hostSymbol;
    apak_jniInit(&cfg);

    memset(&runner, 0, sizeof runner);
    runner.stagedRoot = root;
    runner.mainLib = lib;
    runner.apkPath = "";
    runner.internalDataPath = files;
    runner.externalDataPath = external;

    rc = runSdl2Activity(&runner, lib, "SDL_main");

    check(rc == 0, "the SDL2 driver returns the game's exit status", NULL);
    check(state->setup == 1, "nativeSetupJNI is called first, as SDLActivity's onCreate does", NULL);
    check(state->resolutionOk == 1, "the surface size reaches nativeSetScreenResolution", NULL);
    check(state->width == 1280 && state->height == 720, "the size is the panel's 1280x720", NULL);
    check(state->surfaceCreated == 1, "onNativeSurfaceCreated arrives before the game runs", NULL);
    check(state->surfaceChanged == 1, "onNativeSurfaceChanged follows it", NULL);
    check(state->ran == 1, "SDL_main runs on the driver's thread", NULL);
    check(strcmp(state->func, "SDL_main") == 0, "nativeRunMain names SDL_main, the symbol the APK exports", state->func);
    check(state->argc >= 1, "SDL_main is called with an argv", NULL);

    if (failures == 0) {
        printf("SUCCESS: every SDL2 driver check passed\n");
        return 0;
    }
    printf("FAILED: %d SDL2 driver check(s)\n", failures);
    return 1;
}
