/* fake_sdl1broken.c — an SDL_main library with no SDL Java entry at all.
 *
 * The runner sees SDL_main and classifies the APK as an SDL game, but neither
 * SDL2's nativeSetupJNI nor SDL 1.2's nativeInit exists. The refusal must name
 * the missing native entry and exit 3, not idle. */
#include "actbridge.h"

#include <stdio.h>

ANDROIDRT_EXPORT int SDL_main(int argc, char **argv) {
    (void)argc;
    (void)argv;
    fprintf(stderr, "[fakesdl1broken] SDL_main should not be reached\n");
    return 0;
}
