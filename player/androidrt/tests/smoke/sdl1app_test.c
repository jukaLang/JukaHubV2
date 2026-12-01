/* sdl1app_test.c — the SDL 1.2 driver (src/sdlrun.c) on the host.
 *
 * An SDL 1.2 APK's Java activity calls nativeInit(String), implemented by the
 * APK's libsdl_main.so; that native is the only caller of the game's SDL_main.
 * This test loads a fake SDL 1.2 game (fake_sdl1app.c plus libsdl_main.so from
 * fake_sdl1_native.c) and drives the real driver: it must define SDLActivity,
 * hand SDL the window's Surface, call nativeInit on a thread, and let that
 * native reach SDL_main. Every check prints PASS or FAIL; exit status 0 only
 * when all passed.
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

struct FakeSdl1State {
    int init, ran, argc;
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
    struct FakeSdl1State *state;
    const char *lib = argc > 1 ? argv[1] : "./libfake_sdl1app.so";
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
    /* The real APK's game library does not link libsdl_main.so; Java's
     * System.loadLibrary loads it separately, and it depends on the game
     * library. Load it the same way before driving the runtime. */
    if (!dlopen("libsdl_main.so", RTLD_NOW | RTLD_GLOBAL)) {
        printf("FAIL: cannot load libsdl_main.so — %s\n", dlerror());
        return 1;
    }
    state = (struct FakeSdl1State *)fakeSymbol("fake_sdl1_state");
    if (!state) {
        printf("FAIL: %s exports no fake_sdl1_state\n", lib);
        return 1;
    }

    memset(&cfg, 0, sizeof cfg);
    cfg.packageName = "com.example.sdl1app";
    cfg.activityClass = "com/example/sdl1app/MainActivity";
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

    rc = runSdl1Activity(&runner, lib);

    check(rc == 0, "the SDL 1.2 driver returns the game's exit status", NULL);
    check(state->init == 1, "nativeInit reached the game library", NULL);
    check(state->ran == 1, "SDL_main runs from nativeInit", NULL);
    check(state->argc == 1, "SDL_main is called with an argv", NULL);

    if (failures == 0) {
        printf("SUCCESS: every SDL 1.2 driver check passed\n");
        return 0;
    }
    printf("FAILED: %d SDL 1.2 driver check(s)\n", failures);
    return 1;
}
