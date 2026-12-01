/* fake_sdl1app.c — an SDL 1.2 game's native side for the smoke suite.
 *
 * A real SDL 1.2 APK is split like SDL2 but with a different Java entry: the
 * Java SDLActivity calls nativeInit(String), which the APK's libsdl_main.so
 * implements; that native is the only caller of the game's SDL_main. This fake
 * main library exports SDL_main, and the companion libsdl_main.so fake exports
 * nativeInit and calls SDL_main, so the driver test exercises the same
 * cross-library entry a real Meritous APK has.
 */
#include "actbridge.h"

#include <stdio.h>
#include <string.h>

struct FakeSdl1State {
    int init, ran, argc;
};

ANDROIDRT_EXPORT struct FakeSdl1State fake_sdl1_state;

ANDROIDRT_EXPORT void fake_sdl1_record_init(void) {
    fake_sdl1_state.init = 1;
    fprintf(stderr, "[fakesdl1] nativeInit reached the game library\n");
}

ANDROIDRT_EXPORT int fake_sdl1_run(void) {
    fake_sdl1_state.ran = 1;
    fprintf(stderr, "[fakesdl1] SDL_main\n");
    return 0;
}

ANDROIDRT_EXPORT int SDL_main(int argc, char **argv) {
    (void)argv;
    fake_sdl1_state.argc = argc;
    return fake_sdl1_run();
}
